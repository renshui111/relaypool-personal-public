package pool

import (
	"testing"
	"time"
)

func TestPoolDiagnostics(t *testing.T) {
	p := New(StrategyRoundRobin)
	for _, id := range []string{"denied", "busy", "hidden", "cooling", "standby", "selected"} {
		item := Item{ID: id, Provider: "test", Region: "cn", Enabled: id != "hidden", Priority: 2, MaxInflight: 1}
		if id == "cooling" {
			item.DownUntil = time.Now().Add(time.Minute)
		}
		if id == "standby" {
			item.Priority = 1
		}
		p.Upsert(item)
	}
	x := p.AcquireTarget("busy", "demo", false)
	if !x.OK {
		t.Fatal(x)
	}
	defer p.ReleaseItem(x.Item)
	q := RouteQuery{PublicModel: "demo", AllowedAccounts: []string{"busy", "hidden", "cooling", "standby", "selected"}}
	r := p.PickRoute(q)
	if !r.OK || r.Item.ID != "selected" || r.Stats.Matched != 4 || r.Stats.Candidates != 1 || r.Stats.PrioritySkipped != 1 || r.Stats.Busy != 1 || r.Stats.Cooling != 1 {
		t.Fatal(r.Stats)
	}
	q.PreferAccount = "standby"
	if x := p.PickRoute(q); x.Stats.Strategy != "preferred" || x.Item.ID != "standby" {
		t.Fatal(x.Stats)
	}
	q.AllowedAccounts = []string{"busy", "cooling"}
	if x := p.PickRoute(q); x.OK || x.Stats.Matched != 2 || x.Stats.Busy != 1 || x.Stats.Cooling != 1 || x.Reason == "" {
		t.Fatal(x)
	}
}
