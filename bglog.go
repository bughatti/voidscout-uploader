package main

// Your own totals for each WoW Forever battleground, read from your combat logs
// (2026-12-02, for "Share my battlegrounds"). Only YOUR numbers leave the PC: damage you
// (and your pets) did, the part of it on enemy players, healing that landed, damage taken,
// killing blows, deaths and your biggest damage spells. No other player's name or numbers
// are sent.
//
// Log facts (WoW Forever 1.60.1, COMBAT_LOG_VERSION 22, measured 12-02):
//   - a line is "11/27/2026 13:34:56.430-7  EVENT,fields": local time + UTC offset (hours);
//   - names are "Name-Surname-<ruleset>-<region>" ("Vede-Tinkerline-PvP-US");
//   - a 19-field unit block follows the base fields (and the spell fields), even with
//     ADVANCED_LOG_ENABLED 0: infoGUID, ownerGUID, hp, max hp, ... For SWING_DAMAGE it
//     describes the attacker, so a pet's owner is read there; for SPELL_DAMAGE the target;
//   - the first number after it is the damage done (it equals the target's health drop in
//     11,358 of 16,164 checked pairs; the misses are health regen in between). Heals:
//     amount, base, overhealing.

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const unitBlock = 19

// BgLog is what the server stores per match (store.ForeverBgLog).
type BgLog struct {
	Damage        int64      `json:"dmg"`
	DamagePlayers int64      `json:"dmg_players"`
	Healing       int64      `json:"heal"`
	Taken         int64      `json:"taken"`
	KillingBlows  int        `json:"kb"`
	Deaths        int        `json:"deaths"`
	Top           []BgLogTop `json:"top,omitempty"`
	first, last   int64      // first and last event of yours in the match: how much of it the log covered
	mins          int64      // the match's length
	spells        map[string]int64
}

type BgLogTop struct {
	Name   string `json:"name"`
	Damage int64  `json:"dmg"`
}

// bgWindow is one match to read: from its start to its end plus a minute.
type bgWindow struct {
	From, To int64 // unix seconds
	Key      int64 // the match's start (its id)
	Mins     int64 // its length
}

// splitLog splits the fields of a log line (after the event's time) at commas outside quotes.
func splitLog(s string) []string {
	out := make([]string, 0, 48)
	start, q := 0, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			q = !q
		case ',':
			if !q {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	for i, f := range out {
		if len(f) >= 2 && f[0] == '"' && f[len(f)-1] == '"' {
			out[i] = f[1 : len(f)-1]
		}
	}
	return out
}

// logTime reads a line's time, "M/D/YYYY H:MM:SS.mmm-7" (the offset may also be "+5:30").
func logTime(s string) (int64, bool) {
	sp := strings.IndexByte(s, ' ')
	if sp < 0 {
		return 0, false
	}
	date, clock := s[:sp], s[sp+1:]
	dp := strings.Split(date, "/")
	if len(dp) != 3 {
		return 0, false
	}
	mo, e1 := strconv.Atoi(dp[0])
	d, e2 := strconv.Atoi(dp[1])
	y, e3 := strconv.Atoi(dp[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, false
	}
	// the offset starts at the last + or - (the clock has neither)
	off := strings.LastIndexAny(clock, "+-")
	if off < 0 {
		return 0, false
	}
	tz := clock[off:]
	clock = clock[:off]
	cp := strings.Split(clock, ":")
	if len(cp) != 3 {
		return 0, false
	}
	h, e4 := strconv.Atoi(cp[0])
	mi, e5 := strconv.Atoi(cp[1])
	sec, e6 := strconv.ParseFloat(cp[2], 64)
	if e4 != nil || e5 != nil || e6 != nil {
		return 0, false
	}
	sign := 1
	if tz[0] == '-' {
		sign = -1
	}
	tzh, tzm := tz[1:], "0"
	if c := strings.IndexByte(tzh, ':'); c >= 0 {
		tzh, tzm = tzh[:c], tzh[c+1:]
	}
	oh, e7 := strconv.Atoi(tzh)
	om, e8 := strconv.Atoi(tzm)
	if e7 != nil || e8 != nil {
		return 0, false
	}
	loc := time.FixedZone("", sign*(oh*3600+om*60))
	return time.Date(y, time.Month(mo), d, h, mi, int(sec), 0, loc).Unix(), true
}

// isGUID: the unit block starts with a GUID ("Player-...", "Creature-...", 0000000000000000),
// never a plain number; a log without the block has a number there.
func isGUID(f string) bool {
	if f == "0000000000000000" {
		return true
	}
	return strings.IndexByte(f, '-') > 0
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func friendly(flags string) bool {
	f, err := strconv.ParseUint(strings.TrimPrefix(flags, "0x"), 16, 32)
	return err == nil && f&0x10 != 0 // COMBATLOG_OBJECT_REACTION_FRIENDLY
}

func hostilePlayer(guid, flags string) bool {
	if !strings.HasPrefix(guid, "Player-") {
		return false
	}
	f, err := strconv.ParseUint(strings.TrimPrefix(flags, "0x"), 16, 32)
	return err == nil && f&0x40 != 0 // COMBATLOG_OBJECT_REACTION_HOSTILE
}

// bgLogReader adds up one character's events in a set of match windows.
type bgLogReader struct {
	who  string // "Name-Surname"
	me   string // their GUID, learned from the first line that names them
	pets map[string]bool
	wins []bgWindow
	out  map[int64]*BgLog
}

func newBgLogReader(who string, wins []bgWindow) *bgLogReader {
	sort.Slice(wins, func(i, j int) bool { return wins[i].From < wins[j].From })
	return &bgLogReader{who: who, pets: map[string]bool{}, wins: wins, out: map[int64]*BgLog{}}
}

func (r *bgLogReader) isMine(name string) bool {
	return name == r.who || strings.HasPrefix(name, r.who+"-")
}

func (r *bgLogReader) window(t int64) *BgLog {
	for _, w := range r.wins {
		if t >= w.From && t <= w.To {
			l := r.out[w.Key]
			if l == nil {
				l = &BgLog{spells: map[string]int64{}, mins: w.Mins}
				r.out[w.Key] = l
			}
			return l
		}
		if w.From > t {
			break
		}
	}
	return nil
}

func (r *bgLogReader) line(line string) {
	sep := strings.Index(line, "  ")
	if sep < 0 {
		return
	}
	t, ok := logTime(line[:sep])
	if !ok {
		return
	}
	l := r.window(t)
	if l == nil {
		return
	}
	f := splitLog(strings.TrimRight(line[sep+2:], "\r\n"))
	if len(f) < 9 {
		return
	}
	ev, src, srcName, dst, dstName, dstFlags := f[0], f[1], f[2], f[5], f[6], f[7]
	if r.me == "" {
		if r.isMine(srcName) && strings.HasPrefix(src, "Player-") {
			r.me = src
		} else if r.isMine(dstName) && strings.HasPrefix(dst, "Player-") {
			r.me = dst
		} else {
			return
		}
	}
	// the event's own fields come after the base 8 (+3 for a spell) and the unit block
	pre := 9
	if strings.HasPrefix(ev, "SPELL_") || strings.HasPrefix(ev, "RANGE_") || ev == "DAMAGE_SHIELD" || ev == "DAMAGE_SPLIT" {
		pre = 12
	}
	suf := pre
	if len(f) > pre && isGUID(f[pre]) {
		suf = pre + unitBlock
		// a unit block about the source names its owner: a pet's swing, cast, aura, heal (Codex 12-02:
		// learning only from swings missed pets that only cast spells)
		if len(f) > pre+1 && f[pre] == src && f[pre+1] == r.me && src != r.me {
			r.pets[src] = true
		}
	}
	// what you summon (pets, totems, guardians) is yours too
	if ev == "SPELL_SUMMON" && src == r.me && dst != "" && dst != r.me {
		r.pets[dst] = true
	}
	mine := src == r.me || r.pets[src]
	if src == r.me || dst == r.me {
		if l.first == 0 {
			l.first = t
		}
		l.last = t
	}
	switch ev {
	case "SWING_DAMAGE", "SPELL_DAMAGE", "SPELL_PERIODIC_DAMAGE", "RANGE_DAMAGE", "DAMAGE_SHIELD", "DAMAGE_SPLIT":
		if len(f) <= suf {
			return
		}
		amt := atoi64(f[suf])
		if amt <= 0 {
			return
		}
		// yours = on a target that isn't friendly (DAMAGE_SPLIT is damage moved off someone, never yours)
		if mine && dst != r.me && ev != "DAMAGE_SPLIT" && !friendly(dstFlags) {
			l.Damage += amt
			if hostilePlayer(dst, dstFlags) {
				l.DamagePlayers += amt
			}
			name := "Melee"
			if pre == 12 {
				name = f[10]
			}
			if r.pets[src] {
				name = "Pet: " + name
			}
			l.spells[name] += amt
		}
		if dst == r.me {
			l.Taken += amt
		}
	case "ENVIRONMENTAL_DAMAGE":
		if dst == r.me && len(f) > suf+1 {
			l.Taken += atoi64(f[suf+1]) // the environment type comes first
		}
	case "SPELL_HEAL", "SPELL_PERIODIC_HEAL":
		if mine && len(f) > suf+2 {
			if h := atoi64(f[suf]) - atoi64(f[suf+2]); h > 0 {
				l.Healing += h
			}
		}
	case "PARTY_KILL":
		if mine && hostilePlayer(dst, dstFlags) {
			l.KillingBlows++
		}
	case "UNIT_DIED":
		if dst == r.me {
			l.Deaths++
		}
	}
}

// finish turns the sums into what is sent: matches the logs covered, with the top 5 spells.
func (r *bgLogReader) finish() map[int64]*BgLog {
	done := map[int64]*BgLog{}
	for k, l := range r.out {
		// the log must cover at least half the match (a log that starts or stops mid-match
		// would show a match you barely fought in)
		if l.first == 0 || (l.last-l.first)*2 < l.mins*60 {
			continue
		}
		type kv struct {
			n string
			v int64
		}
		var s []kv
		for n, v := range l.spells {
			s = append(s, kv{n, v})
		}
		sort.Slice(s, func(i, j int) bool { return s[i].v > s[j].v || (s[i].v == s[j].v && s[i].n < s[j].n) })
		for i := 0; i < len(s) && i < 5; i++ {
			l.Top = append(l.Top, BgLogTop{Name: s[i].n, Damage: s[i].v})
		}
		done[k] = l
	}
	return done
}

var reLogName = regexp.MustCompile(`^WoWCombatLog-(\d{6})_(\d{6})\.txt$`)

// readBgLogs reads every combat log in dir that can hold one of the windows.
func readBgLogs(dir, who string, wins []bgWindow) (map[int64]*BgLog, error) {
	if len(wins) == 0 {
		return map[int64]*BgLog{}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	lo, hi := wins[0].From, wins[0].To
	for _, w := range wins {
		lo, hi = min64(lo, w.From), max64(hi, w.To)
	}
	r := newBgLogReader(who, wins)
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "WoWCombatLog") || !strings.HasSuffix(n, ".txt") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().Unix() < lo {
			continue // written last before the first match started
		}
		if m := reLogName.FindStringSubmatch(n); m != nil {
			if st, err := time.ParseInLocation("010206150405", m[1]+m[2], time.Local); err == nil && st.Unix() > hi {
				continue // started after the last match ended
			}
		}
		if err := r.file(filepath.Join(dir, n)); err != nil {
			return nil, err
		}
	}
	return r.finish(), nil
}

func (r *bgLogReader) file(path string) error {
	fh, err := openShared(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		r.line(sc.Text())
	}
	return sc.Err()
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
