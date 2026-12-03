package providers

import (
	"context"
	"testing"
	"time"
)

// Plans a joiner, mover and leaver and runs every action twice against the
// simulator through the registry: the final state must be identical (idempotent).
func TestPlanAndExecuteAgainstSimulator(t *testing.T) {
	ctx := context.Background()
	reg := NewRegistry(Config{ForceSimulated: true})
	run := func(as []Action) (manual int) {
		for _, a := range as {
			p, err := reg.Get(a.Provider)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ { // twice on purpose
				res, err := Execute(ctx, p, a)
				if err != nil {
					t.Fatalf("%s %s: %v", a.Provider, a.Kind, err)
				}
				if res.Status == StatusManual {
					if res.ManualTask == nil {
						t.Fatal("manual result without task")
					}
					if i == 0 {
						manual++
					}
				}
			}
		}
		return
	}
	join := baseEvent(EventJoiner, "Africa/Lagos", day(2026, 3, 16))
	join.NewPack = pack("eng", googleEng, slackEng, notionAll, githubEng)
	as, _ := Plan(join)
	if m := run(as); m != 2 { // notion create + activate have no API
		t.Fatalf("manual tasks = %d", m)
	}
	g, _ := reg.Get("google")
	if us := g.(*Simulated).Users(); len(us) != 1 || us[0].Suspended || len(us[0].Groups) != 2 {
		t.Fatalf("joiner end state: %+v", us)
	}
	mov := baseEvent(EventMover, "Africa/Lagos", day(2026, 4, 1))
	mov.OldPack = pack("eng", googleEng)
	mov.NewPack = pack("fin", AppAccess{Provider: "google", Items: []AccessItem{{Kind: "group", Ref: "fin@acme.com"}, {Kind: "group", Ref: "eng@acme.com"}}})
	as, _ = Plan(mov)
	run(as)
	if us := g.(*Simulated).Users(); len(us[0].Groups) != 2 {
		t.Fatalf("mover end state: %+v", us)
	}
	lv := baseEvent(EventLeaver, "Africa/Lagos", day(2026, 7, 31))
	lv.OldPack = pack("fin", googleEng, slackEng)
	as, _ = Plan(lv)
	run(as)
	if us := g.(*Simulated).Users(); !us[0].Deleted || len(us[0].Groups) != 0 {
		t.Fatalf("leaver end state: %+v", us)
	}
	if as[len(as)-1].RunAt.Sub(as[0].RunAt) < 89*24*time.Hour {
		t.Fatal("retention")
	}
}
