package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// unit block (19 fields) after the base / spell fields, as WoW Forever writes it
func ub(guid, owner string) string {
	return guid + "," + owner + ",3000,3500,200,0,2000,0,0,0,1,0,0,0,1.0,2.0,1460,1.5,60"
}

const (
	me    = "Player-1-0000AAAA"
	foe   = "Player-2-0000BBBB"
	mob   = "Creature-0-1-1-1-1-0000CCCC"
	pet   = "Pet-0-1-1-1-1-0000DDDD"
	pet2  = "Pet-0-1-1-1-1-0000EEEE"
	meN   = `"Testy-Tester-PvP-US",0x511,0x80000000`
	foeN  = `"Foe-Enemy-PvP-US",0x548,0x80000000`
	mobN  = `"Guard",0xa28,0x80000000`
	petN  = `"Wolfie",0x1111,0x80000000`
	noSrc = `0000000000000000,nil,0x80000000,0x80000000`
)

func TestBgLogReader(t *testing.T) {
	ts := "11/28/2026 11:56:00.613-7  " // 18:56:00 UTC
	at := time.Date(2026, 11, 28, 18, 50, 0, 0, time.UTC).Unix()
	lines := []string{
		// before the window: ignored
		"11/28/2026 11:40:00.000-7  SPELL_DAMAGE," + me + "," + meN + "," + foe + "," + foeN + `,1752,"Sinister Strike",0x1,` + ub(foe, "0000000000000000") + ",999,999,-1,1,0,0,0,nil,nil,nil,ST",
		ts + "SPELL_DAMAGE," + me + "," + meN + "," + foe + "," + foeN + `,1752,"Sinister Strike",0x1,` + ub(foe, "0000000000000000") + ",300,350,-1,1,0,0,0,1,nil,nil,ST",
		ts + "SWING_DAMAGE," + me + "," + meN + "," + mob + "," + mobN + "," + ub(me, "0000000000000000") + ",100,120,-1,1,0,0,0,nil,nil,nil",
		// the LANDED copy of a swing is not counted twice
		ts + "SWING_DAMAGE_LANDED," + me + "," + meN + "," + mob + "," + mobN + "," + ub(mob, "0000000000000000") + ",100,120,-1,1,0,0,0,nil,nil,nil",
		// a pet's swing names its owner: counted as yours
		ts + "SWING_DAMAGE," + pet + "," + petN + "," + foe + "," + foeN + "," + ub(pet, me) + ",50,60,-1,1,0,0,0,nil,nil,nil",
		ts + "SPELL_DAMAGE," + foe + "," + foeN + "," + me + "," + meN + `,133,"Fireball, Rank 1",0x4,` + ub(me, "0000000000000000") + ",400,400,-1,4,0,0,0,nil,nil,nil,ST",
		ts + "SPELL_HEAL," + me + "," + meN + "," + me + "," + meN + `,18608,"First Aid",0x1,` + ub(me, "0000000000000000") + ",170,170,20,0,nil",
		// a second pet that only casts: its cast names its owner, then its spell damage counts as yours
		ts + "SPELL_CAST_SUCCESS," + pet2 + "," + petN + "," + foe + "," + foeN + `,17253,"Bite",0x1,` + ub(pet2, me) + ",0",
		ts + "SPELL_DAMAGE," + pet2 + "," + petN + "," + foe + "," + foeN + `,17253,"Bite",0x1,` + ub(foe, "0000000000000000") + ",40,40,-1,1,0,0,0,nil,nil,nil,ST",
		ts + "PARTY_KILL," + me + "," + meN + "," + foe + "," + foeN + ",0",
		ts + "PARTY_KILL," + me + "," + meN + "," + mob + "," + mobN + ",0",
		ts + "UNIT_DIED," + noSrc + "," + me + "," + meN + ",0",
		ts + "ENVIRONMENTAL_DAMAGE," + noSrc + "," + me + "," + meN + "," + ub(me, "0000000000000000") + ",Falling,25,25,0,1,0,0,0,nil,nil,nil",
	}
	r := newBgLogReader("Testy-Tester", []bgWindow{{From: at - 30, To: at + 20*60, Key: at}})
	for _, l := range lines {
		r.line(l)
	}
	got := r.finish()[at]
	if got == nil {
		t.Fatal("no summary for the match")
	}
	want := BgLog{Damage: 490, DamagePlayers: 390, Healing: 150, Taken: 425, KillingBlows: 1, Deaths: 1}
	if got.Damage != want.Damage || got.DamagePlayers != want.DamagePlayers || got.Healing != want.Healing ||
		got.Taken != want.Taken || got.KillingBlows != want.KillingBlows || got.Deaths != want.Deaths {
		t.Fatalf("got %+v, want %+v", *got, want)
	}
	if len(got.Top) != 4 || got.Top[3].Name != "Pet: Bite" || got.Top[0].Name != "Sinister Strike" || got.Top[0].Damage != 300 || got.Top[2].Name != "Pet: Melee" {
		t.Fatalf("top spells: %+v", got.Top)
	}
	// a quoted spell name with a comma stays one field
	if f := splitLog(`SPELL_DAMAGE,a,"x, y",z`); len(f) != 4 || f[2] != "x, y" {
		t.Fatalf("split: %q", f)
	}
	// names (the separate opt-in): other players inside the window AND inside its battleground only;
	// not you, pets, creatures, the player hit before the match, nor anyone met in town during it
	nr := newBgLogReader("Testy-Tester", []bgWindow{{From: at, To: at + 20*60, Key: at, MapID: 529}})
	nr.names = map[int64]map[string]bool{}
	ally := `"Ally-Friend-PvP-US",0x511,0x80000000`
	town := `"Town-Person-PvP-US",0x511,0x80000000`
	heal := func(who, whoN string) string {
		return ts + "SPELL_HEAL," + foe + "," + foeN + "," + who + "," + whoN + `,2050,"Heal",0x2,` + ub(foe, "0000000000000000") + ",100,100,0,0,nil"
	}
	nr.line(ts + `ZONE_CHANGE,1,"Orgrimmar",0`)
	nr.line(heal("Player-4-0000ABCD", town)) // in the window, but still in town
	nr.line(ts + `ZONE_CHANGE,529,"Arathi Basin",0`)
	for _, l := range append(lines, heal("Player-3-0000FFFF", ally)) {
		nr.line(l)
	}
	nr.keepFileNames()
	// another client's file at the same time in the same battleground map: never shows this character, so none kept
	nr.line(ts + `ZONE_CHANGE,529,"Arathi Basin",0`)
	nr.line(heal("Player-5-0000AAAB", `"Other-Client-PvP-US",0x511,0x80000000`))
	nr.keepFileNames()
	if got := nr.names[at]; len(got) != 2 || !got["Foe-Enemy"] || !got["Ally-Friend"] {
		t.Fatalf("names: %v", got)
	}
	for _, c := range [][3]string{{"Player-1", "Name-Surname-PvP-US", "Name-Surname"}, {"Player-1", "Solo", ""}, {"Pet-1", "A-B", ""}, {"Player-1", "Bad Name-X", ""}} {
		if got := playerName(c[0], c[1]); got != c[2] {
			t.Fatalf("playerName(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestLogTime(t *testing.T) {
	cases := map[string]int64{
		"11/28/2026 11:56:00.613-7": time.Date(2026, 11, 28, 18, 56, 0, 0, time.UTC).Unix(),
		"1/2/2027 0:00:01.000+5:30": time.Date(2027, 1, 1, 18, 30, 1, 0, time.UTC).Unix(),
	}
	for in, want := range cases {
		if got, ok := logTime(in); !ok || got != want {
			t.Errorf("%s: got %d %v, want %d", in, got, ok, want)
		}
	}
	if _, ok := logTime("11/28 11:56:00.613"); ok {
		t.Error("a time without a year or offset must not parse")
	}
}

// TestBgRealLogs reads a real VoidHonor.lua + Logs folder when pointed at one (VSU_VH, VSU_LOGS);
// it only prints, so nothing personal ends up in the repo.
func TestBgRealLogs(t *testing.T) {
	vhPath, logsDir := os.Getenv("VSU_VH"), os.Getenv("VSU_LOGS")
	if vhPath == "" || logsDir == "" {
		t.Skip("set VSU_VH and VSU_LOGS to run")
	}
	vh, err := parseVoidHonor(vhPath)
	if err != nil {
		t.Fatal(err)
	}
	for who, ms := range vh.matches {
		var wins []bgWindow
		for _, m := range ms {
			wins = append(wins, bgWindow{From: m.At - 30, To: m.At + int64(m.Mins)*60 + 60, Key: m.At, Mins: int64(m.Mins)})
		}
		start := time.Now()
		logs, err := readBgLogs(logsDir, who, wins)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d matches, %d with a log (%s)", who, len(ms), len(logs), time.Since(start).Round(time.Millisecond))
		for _, m := range ms {
			if l := logs[m.At]; l != nil {
				b, _ := json.Marshal(l)
				t.Logf("  %s %-18s %2d min  %s", time.Unix(m.At, 0).Format("01-02 15:04"), m.Map, m.Mins, b)
			}
		}
	}
	_ = filepath.Join
	_ = strings.Join
}

// TestBgUploadReal sends a real VoidHonor.lua's matches (sharing ticked in a temp copy) to a TEST
// server (VSU_API, never the live one), then again to check nothing is sent twice.
func TestBgUploadReal(t *testing.T) {
	api, vhPath, logsDir := os.Getenv("VSU_API"), os.Getenv("VSU_VH"), os.Getenv("VSU_LOGS")
	if api == "" || vhPath == "" || logsDir == "" {
		t.Skip("set VSU_API, VSU_VH and VSU_LOGS to run")
	}
	if strings.Contains(api, "voidscout.io") {
		t.Fatal("VSU_API must be a test server")
	}
	b, err := os.ReadFile(vhPath)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(strings.ReplaceAll(string(b), "\r\n", "\n"), "VoidHonorDB = {\n", "VoidHonorDB = {\n[\"shareBgs\"] = {\n[\"Vede-Tinkerline\"] = true,\n},\n", 1)
	if !strings.Contains(s, "shareBgs") {
		t.Fatal("no VoidHonorDB in the file")
	}
	tmp := filepath.Join(t.TempDir(), "VoidHonor.lua")
	if err := os.WriteFile(tmp, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	fst := &foreverState{}
	if !runForeverBgsOnce(fst, tmp, logsDir, api, false, true) {
		t.Fatal("first pass failed")
	}
	plain, withLog := 0, 0
	for _, v := range fst.BgSent {
		if v == bgSentLog {
			withLog++
		} else {
			plain++
		}
	}
	t.Logf("sent: %d with a log, %d without", withLog, plain)
	if withLog+plain == 0 {
		t.Fatal("nothing sent")
	}
	before := len(fst.BgSent)
	if !runForeverBgsOnce(fst, tmp, logsDir, api, false, true) || len(fst.BgSent) != before {
		t.Fatal("second pass changed what was sent")
	}
}

// TestBgNamesReal counts the names a real VoidHonor.lua + Logs folder would share (VSU_VH, VSU_LOGS);
// it prints counts only.
func TestBgNamesReal(t *testing.T) {
	vhPath, logsDir := os.Getenv("VSU_VH"), os.Getenv("VSU_LOGS")
	if vhPath == "" || logsDir == "" {
		t.Skip("set VSU_VH and VSU_LOGS to run")
	}
	vh, err := parseVoidHonor(vhPath)
	if err != nil {
		t.Fatal(err)
	}
	for who, ms := range vh.matches {
		var wins []bgWindow
		for _, m := range ms {
			if m.Mins > 0 {
				wins = append(wins, bgWindow{From: m.At, To: m.At + int64(m.Mins)*60, Key: m.At, Mins: int64(m.Mins), MapID: m.MapID})
			}
		}
		start := time.Now()
		names, err := readBgNames(logsDir, who, wins)
		if err != nil {
			t.Fatal(err)
		}
		all := map[string]bool{}
		most := 0
		for _, ns := range names {
			most = max(most, len(ns))
			for _, n := range ns {
				all[n] = true
			}
		}
		t.Logf("%d matches, %d with names, %d different players (most in one match %d), %s", len(wins), len(names), len(all), most, time.Since(start).Round(time.Millisecond))
	}
}
