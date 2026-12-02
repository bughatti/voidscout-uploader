package main

// WoW Forever battlegrounds you share from VoidHonor (2026-12-02).
//
// VoidHonor keeps every battleground you play (VoidHonorDB.bgs: map, won or lost, minutes,
// Rank Points, Honor, honorable kills). Nothing of it leaves the PC unless you tick
// "Share my battlegrounds on voidscout.io" in VoidHonor's settings, per character
// (VoidHonorDB.shareBgs["Name-Surname"] = true). Then this sends that character's matches,
// each with your own totals from your combat log when a log covered it (bglog.go), to
// /api/forever/ingest/bgs. Unticking it (false) asks the server to delete them, once.
//
// State (forever_state.json): which matches went up, and whether with their log.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
)

const (
	bgSentPlain  = 1 // sent without a log summary
	bgSentLog    = 2 // sent with one
	bgLogLookFor = 2 * 24 * time.Hour
)

// BgMatch is one match as the server takes it (store.ForeverBgMatch).
type BgMatch struct {
	At     int64  `json:"at"`
	MapID  int    `json:"map_id"`
	Map    string `json:"map"`
	Mins   int    `json:"mins"`
	Won    *bool  `json:"won"`
	RP     int    `json:"rp"`
	Honor  int    `json:"honor"`
	HK     int    `json:"hk"`
	Level  int    `json:"level"`
	AtCap  bool   `json:"at_cap"`
	Capped bool   `json:"capped"`
	Log    *BgLog `json:"log,omitempty"`
}

// voidHonorFile: one account's VoidHonor.lua, read.
type voidHonorFile struct {
	share   map[string]bool // who -> ticked (true) or unticked (false); absent = never chosen
	matches map[string][]BgMatch
}

// detectForeverVoidHonorPaths: VoidHonor.lua of every account under every _forever_ install,
// with the Logs folder next to it.
func detectForeverVoidHonorPaths() (svs []string, logs []string) {
	for _, install := range foreverInstallPaths() {
		entries, err := os.ReadDir(filepath.Join(install, "WTF", "Account"))
		if err != nil {
			continue
		}
		for _, e := range entries {
			p := filepath.Join(install, "WTF", "Account", e.Name(), "SavedVariables", "VoidHonor.lua")
			if st, err := os.Stat(p); e.IsDir() && err == nil && !st.IsDir() {
				svs = append(svs, p)
				logs = append(logs, filepath.Join(install, "Logs"))
			}
		}
	}
	return svs, logs
}

func parseVoidHonor(path string) (*voidHonorFile, error) {
	L := lua.NewState()
	defer L.Close()
	if err := doFileShared(L, path); err != nil {
		return nil, fmt.Errorf("execute lua: %w", err)
	}
	out := &voidHonorFile{share: map[string]bool{}, matches: map[string][]BgMatch{}}
	db, ok := L.GetGlobal("VoidHonorDB").(*lua.LTable)
	if !ok {
		return out, nil
	}
	if sh, ok := db.RawGetString("shareBgs").(*lua.LTable); ok {
		sh.ForEach(func(k, v lua.LValue) {
			if k.Type() == lua.LTString && v.Type() == lua.LTBool {
				out.share[k.String()] = lua.LVAsBool(v)
			}
		})
	}
	bgs, ok := db.RawGetString("bgs").(*lua.LTable)
	if !ok {
		return out, nil
	}
	bgs.ForEach(func(_, v lua.LValue) {
		t, ok := v.(*lua.LTable)
		if !ok {
			return
		}
		who := strField(t, "who")
		m := BgMatch{
			At: int64(intField(t, "at")), MapID: intField(t, "mapID"), Map: strField(t, "map"), Mins: intField(t, "mins"),
			RP: intField(t, "rp"), Honor: intField(t, "honor"), HK: intField(t, "hk"), Level: intField(t, "level"),
			AtCap: boolField(t, "atCap"), Capped: boolField(t, "capped"),
		}
		if w := t.RawGetString("won"); w.Type() == lua.LTBool {
			b := lua.LVAsBool(w)
			m.Won = &b
		}
		if who == "" || m.At == 0 || m.MapID == 0 {
			return
		}
		out.matches[who] = append(out.matches[who], m)
	})
	return out, nil
}

func bgKey(who string, at int64) string { return who + "|" + strconv.FormatInt(at, 10) }

// runForeverBgsOnce sends what changed in one VoidHonor.lua. Returns false when something
// should be tried again.
func runForeverBgsOnce(fst *foreverState, svPath, logsDir, apiBase string, dryRun, verbose bool) bool {
	vh, err := parseVoidHonor(svPath)
	if err != nil {
		log.Printf("forever bgs: parse error: %v", err)
		return false
	}
	if fst.BgSent == nil {
		fst.BgSent = map[string]int{}
	}
	if fst.BgWithdrawn == nil {
		fst.BgWithdrawn = map[string]bool{}
	}
	if fst.BgKey == "" {
		fst.BgKey = newBgKey()
	}
	// the hidden realm the game gives your own character (VoidScout's "me"), so an in-game opt-out finds you
	self := voidScoutSelf(filepath.Join(filepath.Dir(svPath), "VoidScout.lua"))
	ok := true
	whos := make([]string, 0, len(vh.share))
	for w := range vh.share {
		whos = append(whos, w)
	}
	sort.Strings(whos)
	for _, who := range whos {
		if !vh.share[who] {
			// unticked: delete what this character shared, once
			// (always once, even when this PC's record of what went up was lost: Codex 12-02)
			if fst.BgWithdrawn[who] {
				continue
			}
			log.Printf("forever bgs: sharing turned off for %s: asking the server to delete its matches", who)
			if dryRun {
				continue
			}
			if _, code, err := postBgs(apiBase, who, fst.BgKey, aliasFor(self, who), false, nil); err != nil {
				log.Printf("forever bgs: delete failed: %v", err)
				if code != http.StatusForbidden {
					ok = false
				}
				continue
			}
			fst.BgWithdrawn[who] = true
			forgetSent(fst, who)
			continue
		}
		delete(fst.BgWithdrawn, who)
		// what to send: never sent, or sent without a log while a log may still show up
		now := time.Now()
		var todo []BgMatch
		var wins []bgWindow
		for _, m := range vh.matches[who] {
			st := fst.BgSent[bgKey(who, m.At)]
			end := m.At + int64(m.Mins)*60 + 60
			if st == 0 || (st == bgSentPlain && now.Sub(time.Unix(end, 0)) < bgLogLookFor) {
				todo = append(todo, m)
				wins = append(wins, bgWindow{From: m.At - 30, To: end, Key: m.At, Mins: int64(m.Mins)})
			}
		}
		if len(todo) == 0 {
			continue
		}
		logs, err := readBgLogs(logsDir, who, wins)
		if err != nil && verbose {
			log.Printf("forever bgs: combat logs: %v", err)
		}
		var send []BgMatch
		for _, m := range todo {
			if l := logs[m.At]; l != nil {
				m.Log = l
			}
			if fst.BgSent[bgKey(who, m.At)] == bgSentPlain && m.Log == nil {
				continue // still no log for it: nothing new to say
			}
			send = append(send, m)
		}
		if len(send) == 0 {
			continue
		}
		withLog := 0
		for _, m := range send {
			if m.Log != nil {
				withLog++
			}
		}
		log.Printf("forever bgs: %s: sending %d matches (%d with your combat-log totals)", who, len(send), withLog)
		if dryRun {
			for _, m := range send {
				b, _ := json.Marshal(m)
				log.Printf("  [DRY bgs] %s", b)
			}
			continue
		}
		for i := 0; i < len(send); i += 200 {
			batch := send[i:min(i+200, len(send))]
			resp, code, err := postBgs(apiBase, who, fst.BgKey, aliasFor(self, who), true, batch)
			if code == http.StatusForbidden {
				// another PC's uploader shares this character: nothing to retry from here
				log.Printf("forever bgs: %s is shared from another PC's uploader: not sent", who)
				break
			}
			if err != nil {
				log.Printf("forever bgs: upload failed: %v", err)
				ok = false
				break
			}
			if resp.Reason == "opted_out" {
				log.Printf("forever bgs: %s opted out on voidscout.io: nothing is kept", who)
			} else {
				log.Printf("forever bgs: sent %d: new %d, showing %d, waiting for Blizzard's record %d", len(batch), resp.New, resp.Shown, resp.Waiting)
			}
			for _, m := range batch {
				st := bgSentPlain
				if m.Log != nil {
					st = bgSentLog
				}
				fst.BgSent[bgKey(who, m.At)] = st
			}
		}
	}
	return ok
}

func forgetSent(fst *foreverState, who string) {
	p := who + "|"
	for k := range fst.BgSent {
		if len(k) > len(p) && k[:len(p)] == p {
			delete(fst.BgSent, k)
		}
	}
}

type bgResponse struct {
	New     int    `json:"new"`
	Shown   int    `json:"shown"`
	Waiting int    `json:"waiting"`
	Reason  string `json:"reason"`
}

// newBgKey: this PC's random key; the server lets only the key that first shared a character
// add to or delete its matches.
func newBgKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// voidScoutSelf reads "Name-<hidden realm>" from VoidScout's SavedVariables (VoidScoutDB.me.key), "" if none.
func voidScoutSelf(path string) string {
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	L := lua.NewState()
	defer L.Close()
	if doFileShared(L, path) != nil {
		return ""
	}
	if db, ok := L.GetGlobal("VoidScoutDB").(*lua.LTable); ok {
		if me, ok := db.RawGetString("me").(*lua.LTable); ok {
			return strField(me, "key")
		}
	}
	return ""
}

// aliasFor: the hidden realm when VoidScout's own character has who's first name
func aliasFor(self, who string) string {
	sn, sr, ok1 := strings.Cut(self, "-")
	wn, _, ok2 := strings.Cut(who, "-")
	if !ok1 || !ok2 || !strings.EqualFold(sn, wn) {
		return ""
	}
	return sr
}

func postBgs(apiBase, who, key, alias string, share bool, ms []BgMatch) (*bgResponse, int, error) {
	if ms == nil {
		ms = []BgMatch{}
	}
	body, _ := json.Marshal(map[string]any{"who": who, "share": share, "key": key, "alias": alias, "matches": ms})
	req, err := http.NewRequest("POST", apiBase+"/api/forever/ingest/bgs", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "voidscout-uploader/"+currentVersion)
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out bgResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("decode response: %w", err)
	}
	return &out, resp.StatusCode, nil
}
