package pool

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestIndexedCatalogFollowsEveryMutation(t *testing.T) {
	p := New(StrategyRoundRobin)
	original := []Item{item("b", withModel("GPT_5_2")), item("a", withModel("GPT_5_2")), item("empty", withModel()), item("unknown")}
	p.SyncFromStore(original)
	if original[0].ID != "b" {
		t.Fatal("sorted caller input")
	}
	original[0].Models[0] = "changed"
	check := func(id, model string, want bool) {
		t.Helper()
		q := RouteQuery{PublicModel: model, AllowedAccounts: []string{id}}
		if p.PickRoute(q).OK != want || (p.LenRoute(q) == 1) != want {
			t.Fatalf("%s %s: want %t", id, model, want)
		}
	}
	check("unknown", "any", true)
	check("empty", "any", false)
	check("b", "gpt-5.2", true)
	p.MarkOK("a", "proven")
	check("a", "proven", true)
	p.MergeModels("a", []string{"other"})
	check("a", "proven", true)
	check("a", "gpt-5.2", false)
	check("b", "gpt-5.2", true)
	p.SetConfiguredModels("a", []string{"manual"})
	check("a", "proven", false)
	check("a", "manual", true)
	p.Upsert(item("a"))
	check("a", "manual", true)
	check("a", "other", false)
	updated := item("a", withModel("new"))
	updated.Binding = 2
	p.SyncFromStore([]Item{updated})
	check("a", "manual", false)
	check("a", "new", true)
	check("b", "gpt-5.2", false)
}

func TestLargePermissionSetAndRetryHints(t *testing.T) {
	p := New(StrategyRoundRobin)
	ids := make([]string, 32)
	for i := range ids {
		id := fmt.Sprintf("acc-%02d", 31-i)
		ids[i] = id
		p.Upsert(item(id, withModel("test")))
	}
	q := RouteQuery{AllowedAccounts: ids[1:], PublicModel: "test", PreferAccount: ids[0]}
	before := slices.Clone(ids)
	if p.CountRoute(q, 3) != 3 || p.LenRoute(q) != 31 || p.PickRoute(q).Item.ID == ids[0] {
		t.Fatal("permission filter was not enforced")
	}
	if !slices.Equal(ids, before) {
		t.Fatal("mutated caller policy")
	}
	sorted := slices.Clone(ids[1:])
	slices.Sort(sorted)
	if rotationKey(q) != rotationKey(RouteQuery{AllowedAccounts: sorted, PublicModel: "test"}) {
		t.Fatal("unstable cursor key")
	}
	if p.LenRoute(RouteQuery{AllowedAccounts: []string{}}) != 0 || p.LenRoute(RouteQuery{}) != 32 {
		t.Fatal("empty and nil policies differ")
	}
	p.SyncFromStore([]Item{item("z"), item("a")})
	if got := p.PermittedIDs(nil, "", nil); !slices.Equal(got, []string{"a", "z"}) {
		t.Fatal(got)
	}
	if len(p.PermittedIDs(map[string]struct{}{}, "", nil)) != 0 || len(p.PermittedIDs(nil, "", map[string]bool{})) != 0 {
		t.Fatal("empty policy permitted accounts")
	}
}

func TestSyncSharedCooldownOrder(t *testing.T) {
	p := New(StrategyRoundRobin)
	a, b, c := item("a"), item("b"), item("c", withRegion("global"))
	for _, it := range []*Item{&a, &b, &c} {
		it.QuotaScope = "shared"
		it.QuotaGroup = "team"
	}
	b.GroupDownUntil = time.Now().Add(time.Hour)
	p.SyncFromStore([]Item{a, b, c})
	for _, id := range []string{"a", "b"} {
		result := p.PickRoute(RouteQuery{AllowedAccounts: []string{id}})
		if result.Reason != ReasonAllCooling || !result.RetryAt.Equal(b.GroupDownUntil) {
			t.Fatal(id, result.Reason)
		}
	}
	if result := p.PickRoute(RouteQuery{}); !result.OK || result.Item.ID != "c" {
		t.Fatal("cooldown crossed region")
	}
}
