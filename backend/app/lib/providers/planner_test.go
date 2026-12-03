package providers

import (
	"strings"
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func pack(name string, apps ...AppAccess) Pack { return Pack{Name: name, Apps: apps} }

var (
	googleEng = AppAccess{Provider: "google", Items: []AccessItem{{Kind: "group", Ref: "eng@acme.com"}, {Kind: "group", Ref: "all@acme.com"}}}
	slackEng  = AppAccess{Provider: "slack", Items: []AccessItem{{Kind: "group", Ref: "S01"}}}
	notionAll = AppAccess{Provider: "notion"}
	githubEng = AppAccess{Provider: "github", Items: []AccessItem{{Kind: "team", Ref: "backend"}}}
)

func find(t *testing.T, as []Action, prov string, kind ActionKind) []Action {
	t.Helper()
	var out []Action
	for _, a := range as {
		if a.Provider == prov && a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

func one(t *testing.T, as []Action, prov string, kind ActionKind) Action {
	t.Helper()
	got := find(t, as, prov, kind)
	if len(got) != 1 {
		t.Fatalf("want exactly one %s/%s, got %d in %+v", prov, kind, len(got), as)
	}
	return got[0]
}

func baseEvent(kind EventKind, tz string, d time.Time) Event {
	return Event{Kind: kind, EmployeeID: "emp-1", User: testUser, Timezone: tz, Date: d}
}

func TestJoinerSchedule(t *testing.T) {
	ev := baseEvent(EventJoiner, "Africa/Lagos", day(2026, 3, 16)) // UTC+1 all year
	ev.NewPack = pack("eng", googleEng, slackEng, notionAll)
	as, err := Plan(ev)
	if err != nil {
		t.Fatal(err)
	}
	create := one(t, as, "google", ActionCreate)
	if want := time.Date(2026, 3, 13, 7, 0, 0, 0, time.UTC); !create.RunAt.Equal(want) { // 08:00 WAT = 07:00Z, 3 days before
		t.Fatalf("create at %v want %v", create.RunAt, want)
	}
	act := one(t, as, "google", ActionActivate)
	if want := time.Date(2026, 3, 16, 7, 0, 0, 0, time.UTC); !act.RunAt.Equal(want) {
		t.Fatalf("activate at %v want %v", act.RunAt, want)
	}
	if act.LocalRunAt != "2026-03-16T08:00:00+01:00" {
		t.Fatal(act.LocalRunAt)
	}
	adds := find(t, as, "google", ActionAddGroup)
	if len(adds) != 2 {
		t.Fatalf("adds %d", len(adds))
	}
	for _, a := range adds {
		if !a.RunAt.Equal(create.RunAt) || len(a.DependsOn) != 1 || a.DependsOn[0] != create.Key {
			t.Fatalf("add must follow create: %+v", a)
		}
		if a.Group == nil || a.Group.ID == "" {
			t.Fatal("group missing")
		}
	}
	if len(act.DependsOn) != 3 || act.DependsOn[0] != create.Key {
		t.Fatalf("activate depends on create and adds: %v", act.DependsOn)
	}
	// manual fallback: notion has no API
	nc := one(t, as, "notion", ActionCreate)
	if !nc.Manual {
		t.Fatal("notion create must be manual")
	}
	if google := one(t, as, "google", ActionCreate); google.Manual {
		t.Fatal("google must not be manual")
	}
	// ordered by run time, then provider
	for i := 1; i < len(as); i++ {
		if as[i].RunAt.Before(as[i-1].RunAt) {
			t.Fatal("not ordered")
		}
	}
	// every action has a unique key
	seen := map[string]bool{}
	for _, a := range as {
		if seen[a.Key] {
			t.Fatalf("duplicate key %s", a.Key)
		}
		seen[a.Key] = true
	}
}

func TestPlanIsDeterministicAndIdempotent(t *testing.T) {
	ev := baseEvent(EventJoiner, "Europe/London", day(2026, 6, 1))
	ev.NewPack = pack("eng", slackEng, googleEng, githubEng)
	a1, _ := Plan(ev)
	ev.NewPack = pack("eng", githubEng, googleEng, slackEng) // input order must not matter
	a2, _ := Plan(ev)
	if len(a1) != len(a2) {
		t.Fatal("len")
	}
	for i := range a1 {
		if a1[i].Key != a2[i].Key || !a1[i].RunAt.Equal(a2[i].RunAt) {
			t.Fatalf("plan not stable at %d: %+v vs %+v", i, a1[i], a2[i])
		}
	}
	// a different employee or date changes every key
	ev.EmployeeID = "emp-2"
	a3, _ := Plan(ev)
	if a3[0].Key == a1[0].Key {
		t.Fatal("keys must be per employee")
	}
}

func TestJoinerClampedToNow(t *testing.T) {
	ev := baseEvent(EventJoiner, "Africa/Lagos", day(2026, 3, 16))
	ev.NewPack = pack("eng", googleEng)
	ev.Now = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) // late hire: 3 day lead already passed
	as, _ := Plan(ev)
	if c := one(t, as, "google", ActionCreate); !c.RunAt.Equal(ev.Now) {
		t.Fatalf("create should run now: %v", c.RunAt)
	}
	if a := one(t, as, "google", ActionActivate); !a.RunAt.Equal(time.Date(2026, 3, 16, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("activate stays on start date: %v", a.RunAt)
	}
}

func TestMoverSchedule(t *testing.T) {
	ev := baseEvent(EventMover, "Africa/Nairobi", day(2026, 5, 4)) // UTC+3
	ev.OldPack = pack("ops", googleEng, AppAccess{Provider: "slack", Items: []AccessItem{{Kind: "group", Ref: "S-OPS"}}}, AppAccess{Provider: "zoom"})
	ev.NewPack = pack("eng",
		AppAccess{Provider: "google", Items: []AccessItem{{Kind: "group", Ref: "eng@acme.com"}, {Kind: "group", Ref: "new@acme.com"}}},
		AppAccess{Provider: "slack", Items: []AccessItem{{Kind: "group", Ref: "S01"}}},
		githubEng)
	as, err := Plan(ev)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 5, 4, 5, 0, 0, 0, time.UTC)  // 08:00 EAT
	rm := time.Date(2026, 5, 18, 5, 0, 0, 0, time.UTC) // +14 days
	// google: only the new item is added (eng@ already held), all@ removed after 14 days
	adds := find(t, as, "google", ActionAddGroup)
	if len(adds) != 1 || adds[0].Group.ID != "new@acme.com" || !adds[0].RunAt.Equal(at) {
		t.Fatalf("%+v", adds)
	}
	rems := find(t, as, "google", ActionRemoveGroup)
	if len(rems) != 1 || rems[0].Group.ID != "all@acme.com" || !rems[0].RunAt.Equal(rm) {
		t.Fatalf("%+v", rems)
	}
	if len(find(t, as, "google", ActionCreate)) != 0 || len(find(t, as, "google", ActionSuspend)) != 0 {
		t.Fatal("existing app is neither created nor suspended")
	}
	// github is new: created+added+activated at the effective date
	if c := one(t, as, "github", ActionCreate); !c.RunAt.Equal(at) {
		t.Fatal(c.RunAt)
	}
	one(t, as, "github", ActionActivate)
	one(t, as, "github", ActionAddGroup)
	// slack: swap group
	if s := find(t, as, "slack", ActionAddGroup); len(s) != 1 || s[0].Group.ID != "S01" {
		t.Fatal(s)
	}
	if s := find(t, as, "slack", ActionRemoveGroup); len(s) != 1 || s[0].Group.ID != "S-OPS" || !s[0].RunAt.Equal(rm) {
		t.Fatal(s)
	}
	// zoom dropped from pack: suspended after the grace period (manual: no API)
	z := one(t, as, "zoom", ActionSuspend)
	if !z.RunAt.Equal(rm) || !z.Manual {
		t.Fatalf("%+v", z)
	}
	// removals never precede additions
	for _, r := range find(t, as, "google", ActionRemoveGroup) {
		if len(r.DependsOn) == 0 {
			t.Fatal("removal should depend on additions")
		}
	}
}

func TestLeaverSchedule(t *testing.T) {
	ev := baseEvent(EventLeaver, "Africa/Lagos", day(2026, 7, 31))
	ev.OldPack = pack("eng", googleEng, githubEng, notionAll)
	as, err := Plan(ev)
	if err != nil {
		t.Fatal(err)
	}
	s := one(t, as, "google", ActionSuspend)
	if want := time.Date(2026, 7, 31, 16, 0, 0, 0, time.UTC); !s.RunAt.Equal(want) { // 17:00 WAT
		t.Fatalf("suspend %v", s.RunAt)
	}
	d := one(t, as, "google", ActionDelete)
	if want := time.Date(2026, 10, 29, 16, 0, 0, 0, time.UTC); !d.RunAt.Equal(want) { // +90 days
		t.Fatalf("delete %v", d.RunAt)
	}
	if len(d.DependsOn) != 1 || d.DependsOn[0] != s.Key {
		t.Fatal("delete depends on suspend")
	}
	if !one(t, as, "notion", ActionSuspend).Manual || !one(t, as, "notion", ActionDelete).Manual {
		t.Fatal("notion manual")
	}
	// github can suspend/delete through the API (membership removal)
	if one(t, as, "github", ActionSuspend).Manual {
		t.Fatal("github suspend via API")
	}
	if got := d.RunAt.Sub(s.RunAt); got != 90*24*time.Hour {
		t.Fatalf("90 day retention in UTC for a fixed offset zone, got %v", got)
	}
}

// Timezone and DST behaviour: schedules are expressed in local wall-clock time.
func TestPlannerTimezonesAndDST(t *testing.T) {
	type tc struct {
		name, tz   string
		kind       EventKind
		date       time.Time
		action     ActionKind
		wantUTC    time.Time
		wantLocalS string
	}
	cases := []tc{
		// US spring forward is 2026-03-08 (02:00 EST -> EDT). Joiner Mar 10: create Mar 7 08:00 EST, activate Mar 10 08:00 EDT.
		{"NY create before spring forward", "America/New_York", EventJoiner, day(2026, 3, 10), ActionCreate, time.Date(2026, 3, 7, 13, 0, 0, 0, time.UTC), "2026-03-07T08:00:00-05:00"},
		{"NY activate after spring forward", "America/New_York", EventJoiner, day(2026, 3, 10), ActionActivate, time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC), "2026-03-10T08:00:00-04:00"},
		// US fall back 2026-11-01. Joiner Nov 2.
		{"NY create before fall back", "America/New_York", EventJoiner, day(2026, 11, 2), ActionCreate, time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC), "2026-10-30T08:00:00-04:00"},
		{"NY activate after fall back", "America/New_York", EventJoiner, day(2026, 11, 2), ActionActivate, time.Date(2026, 11, 2, 13, 0, 0, 0, time.UTC), "2026-11-02T08:00:00-05:00"},
		// Leaver 90 days across the fall-back: wall clock stays 17:00 local.
		{"NY leaver delete across fall back", "America/New_York", EventLeaver, day(2026, 9, 1), ActionDelete, time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC), "2026-11-30T17:00:00-05:00"},
		{"NY leaver suspend in EDT", "America/New_York", EventLeaver, day(2026, 9, 1), ActionSuspend, time.Date(2026, 9, 1, 21, 0, 0, 0, time.UTC), "2026-09-01T17:00:00-04:00"},
		// Europe/London BST starts 2026-03-29.
		{"London activate in BST", "Europe/London", EventJoiner, day(2026, 3, 30), ActionActivate, time.Date(2026, 3, 30, 7, 0, 0, 0, time.UTC), "2026-03-30T08:00:00+01:00"},
		{"London create in GMT", "Europe/London", EventJoiner, day(2026, 3, 30), ActionCreate, time.Date(2026, 3, 27, 8, 0, 0, 0, time.UTC), "2026-03-27T08:00:00+00:00"},
		// Southern hemisphere: Sydney DST ends 2026-04-05, starts 2026-10-04.
		{"Sydney activate AEDT", "Australia/Sydney", EventJoiner, day(2026, 3, 2), ActionActivate, time.Date(2026, 3, 1, 21, 0, 0, 0, time.UTC), "2026-03-02T08:00:00+11:00"},
		{"Sydney activate AEST", "Australia/Sydney", EventJoiner, day(2026, 6, 1), ActionActivate, time.Date(2026, 5, 31, 22, 0, 0, 0, time.UTC), "2026-06-01T08:00:00+10:00"},
		// Half hour offset and no DST.
		{"Kolkata leaver", "Asia/Kolkata", EventLeaver, day(2026, 12, 31), ActionSuspend, time.Date(2026, 12, 31, 11, 30, 0, 0, time.UTC), "2026-12-31T17:00:00+05:30"},
		// Date line zones.
		{"Auckland leaver NZDT", "Pacific/Auckland", EventLeaver, day(2026, 1, 15), ActionSuspend, time.Date(2026, 1, 15, 4, 0, 0, 0, time.UTC), "2026-01-15T17:00:00+13:00"},
		{"Honolulu activate", "Pacific/Honolulu", EventJoiner, day(2026, 1, 15), ActionActivate, time.Date(2026, 1, 15, 18, 0, 0, 0, time.UTC), "2026-01-15T08:00:00-10:00"},
		// Mover across DST: effective 2026-03-02 NY (EST), removal 14 days later is in EDT.
		{"NY mover remove after DST change", "America/New_York", EventMover, day(2026, 3, 2), ActionRemoveGroup, time.Date(2026, 3, 16, 12, 0, 0, 0, time.UTC), "2026-03-16T08:00:00-04:00"},
		{"NY mover add before DST change", "America/New_York", EventMover, day(2026, 3, 2), ActionAddGroup, time.Date(2026, 3, 2, 13, 0, 0, 0, time.UTC), "2026-03-02T08:00:00-05:00"},
		// Month/year rollovers.
		{"Lagos year rollover create", "Africa/Lagos", EventJoiner, day(2027, 1, 2), ActionCreate, time.Date(2026, 12, 30, 7, 0, 0, 0, time.UTC), "2026-12-30T08:00:00+01:00"},
		{"Lagos leaver leap-year delete", "Africa/Lagos", EventLeaver, day(2027, 12, 1), ActionDelete, time.Date(2028, 2, 29, 16, 0, 0, 0, time.UTC), "2028-02-29T17:00:00+01:00"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			ev := baseEvent(c.kind, c.tz, c.date)
			switch c.kind {
			case EventJoiner:
				ev.NewPack = pack("p", googleEng)
			case EventLeaver:
				ev.OldPack = pack("p", googleEng)
			case EventMover:
				ev.OldPack = pack("old", AppAccess{Provider: "google", Items: []AccessItem{{Kind: "group", Ref: "old@x"}}})
				ev.NewPack = pack("new", AppAccess{Provider: "google", Items: []AccessItem{{Kind: "group", Ref: "new@x"}}})
			}
			as, err := Plan(ev)
			if err != nil {
				t.Fatal(err)
			}
			a := find(t, as, "google", c.action)
			if len(a) == 0 {
				t.Fatalf("no %s action", c.action)
			}
			got := a[0]
			if !got.RunAt.Equal(c.wantUTC) {
				t.Fatalf("RunAt = %s, want %s", got.RunAt.Format(time.RFC3339), c.wantUTC.Format(time.RFC3339))
			}
			if got.LocalRunAt != c.wantLocalS && !(strings.HasSuffix(c.wantLocalS, "+00:00") && strings.HasSuffix(got.LocalRunAt, "Z")) {
				t.Fatalf("local = %s, want %s", got.LocalRunAt, c.wantLocalS)
			}
		})
	}
}

// Wall-clock times that do not exist (spring forward gap) normalise forward
// instead of panicking or producing zero values.
func TestPlannerHandlesNonexistentLocalTime(t *testing.T) {
	// Santiago moves 2026-09-06 00:00 -> 01:00; 08:00 exists, so use the constants via localAt directly.
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	p := &planner{ev: Event{Date: day(2026, 9, 6)}, loc: loc}
	got := p.localAt(0, 0)
	if got.IsZero() || got.Before(day(2026, 9, 5).Add(22*time.Hour)) || got.After(day(2026, 9, 6).Add(6*time.Hour)) {
		t.Fatalf("gap time should normalise to a nearby instant, got %v", got)
	}
}

func TestPlanValidation(t *testing.T) {
	good := baseEvent(EventJoiner, "Africa/Lagos", day(2026, 3, 16))
	good.NewPack = pack("p", googleEng)
	bad := map[string]func(*Event){
		"no employee": func(e *Event) { e.EmployeeID = "" },
		"bad email":   func(e *Event) { e.User.Email = "nope" },
		"no date":     func(e *Event) { e.Date = time.Time{} },
		"no tz":       func(e *Event) { e.Timezone = "" },
		"bad tz":      func(e *Event) { e.Timezone = "Mars/Olympus" },
		"bad kind":    func(e *Event) { e.Kind = "promotion" },
	}
	for n, mut := range bad {
		ev := good
		mut(&ev)
		if _, err := Plan(ev); err == nil {
			t.Errorf("%s: want error", n)
		}
	}
	// empty packs plan to nothing
	ev := good
	ev.NewPack = Pack{}
	if as, err := Plan(ev); err != nil || len(as) != 0 {
		t.Fatalf("%v %v", as, err)
	}
}

func TestPlannerCapabilityOverrides(t *testing.T) {
	ev := baseEvent(EventLeaver, "UTC", day(2026, 7, 31))
	ev.OldPack = pack("p", googleEng, AppAccess{Provider: "custom-app"})
	ev.Caps = map[string]Capabilities{"google": {API: true, Create: true}} // cannot suspend or delete
	as, _ := Plan(ev)
	if !one(t, as, "google", ActionSuspend).Manual {
		t.Fatal("capability gap must become manual")
	}
	if !one(t, as, "custom-app", ActionSuspend).Manual {
		t.Fatal("unknown providers are manual")
	}
}

func TestCapabilitiesSupports(t *testing.T) {
	if (Capabilities{}).Supports(ActionCreate) {
		t.Fatal("no API")
	}
	c := Full()
	for _, k := range []ActionKind{ActionCreate, ActionUpdate, ActionSuspend, ActionActivate, ActionDelete, ActionAddGroup, ActionRemoveGroup} {
		if !c.Supports(k) {
			t.Fatal(k)
		}
	}
	if c.Supports("bogus") {
		t.Fatal("bogus")
	}
}

func TestManualTaskText(t *testing.T) {
	m := manualTaskFor("notion", ActionAddGroup, testUser, &GroupRef{ID: "g", Name: "Eng space"})
	if !strings.Contains(m.Title, "ada.obi@acme.com") || !strings.Contains(m.Instructions, "Eng space") || m.Action != "add_group" {
		t.Fatalf("%+v", m)
	}
	m = manualTaskFor("notion", ActionCreate, UserSpec{Email: "x@y.com"}, &GroupRef{ID: "gid"})
	if !strings.Contains(m.Instructions, "gid") {
		t.Fatal(m.Instructions)
	}
}
