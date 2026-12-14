package pool

import (
	"fmt"
	"testing"
)

// Keep setup out of the measurements. The last model forces a full search
// when a route has no index. Every synthetic account has an independent quota.
func BenchmarkPoolScale(b *testing.B) {
	models := make([]string, 64)
	for i := range models {
		models[i] = fmt.Sprintf("gpt-5.2-variant-%d", i)
	}
	items := make([]Item, 1000)
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = fmt.Sprintf("acc_%04d", len(items)-i)
		items[i] = item(ids[i], withModel(models...))
	}
	b.Run("cold_sync", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			New(StrategyRoundRobin).SyncFromStore(items)
		}
	})
	p := New(StrategyRoundRobin)
	p.SyncFromStore(items)
	b.Run("reload", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p.SyncFromStore(items)
		}
	})
	q := RouteQuery{PublicModel: "GPT_5_2_variant_63", AllowedAccounts: ids, ProviderFilter: "workbuddy"}
	b.Run("restricted", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !p.PickRoute(q).OK {
				b.Fatal("no candidate")
			}
		}
	})
	b.Run("missing", func(b *testing.B) {
		q.PublicModel = "not-in-catalog"
		b.ReportAllocs()
		for b.Loop() {
			if p.PickRoute(q).Reason != ReasonNoAccounts {
				b.Fatal("unexpected candidate")
			}
		}
	})
}
