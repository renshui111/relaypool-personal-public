package pool

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestAdaptiveSelectionAndPriority(t *testing.T) {
	p := New(StrategyAdaptive)
	for _, id := range []string{"fast", "slow", "backup"} {
		it := item(id)
		if id == "backup" {
			it.Priority = -1
		}
		p.Upsert(it)
		it, _ = p.ByID(id)
		for range 4 {
			if id == "slow" {
				p.ObserveQuality(it, 8*time.Second, false)
			} else {
				p.ObserveQuality(it, time.Millisecond, true)
			}
		}
	}
	q := RouteQuery{}
	n := map[string]int{}
	for range 200 {
		it, ok := p.Pick(q)
		if !ok {
			t.Fatal("unavailable")
		}
		n[it.ID]++
	}
	if n["fast"] <= n["slow"] || n["slow"] == 0 || n["backup"] != 0 {
		t.Fatal(n)
	}
	rows := p.Diagnose(q)
	if len(rows) != 3 || rows[0].ID != "backup" || rows[0].Reason != "standby" {
		t.Fatal(rows)
	}
}
func TestReserveWindowsExpiryAndIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := New("round_robin")
		p.Upsert(item("a"))
		a, _ := p.ByID("a")
		start := time.Now()
		old := a
		old.Binding++
		w := []Window{{"short", 95, start.Add(time.Minute)}, {"unknown", 99, time.Time{}}}
		p.SetThreshold(90)
		p.ObserveWindows(old, true, start, w)
		p.ObserveQuality(old, time.Second, false)
		q := RouteQuery{}
		if _, ok := p.Pick(q); !ok {
			t.Fatal("stale credential")
		}
		p.ObserveWindows(a, true, start, w)
		p.ObserveWindows(a, true, start.Add(-time.Second), []Window{{"short", 1, start.Add(time.Minute)}})
		p.ObserveWindows(a, true, start, []Window{{"long", 12, start.Add(time.Hour)}})
		p.ObserveQuality(a, time.Second, true)
		p.Upsert(a)
		v, _ := p.ByID("a")
		if v.Quality.Samples != 1 || p.Diagnose(q)[0].Reason != "reserve" {
			t.Fatal(v)
		}
		if _, ok := p.Pick(q); ok {
			t.Fatal("quota hold ignored")
		}
		p.SetThreshold(0)
		if _, ok := p.Pick(q); !ok {
			t.Fatal("off")
		}
		p.SetThreshold(90)
		time.Sleep(61 * time.Second)
		if _, ok := p.Pick(q); !ok {
			t.Fatal("expired window blocks")
		}
	})
}
func TestReserveModelIsolation(t *testing.T) {
	for _, tc := range []struct{ provider, label, model string }{{"claude", "Sonnet 7 天", "claude-sonnet-4"}, {"antigravity", "gemini-demo", "gemini-demo"}} {
		p := New(StrategyAdaptive)
		p.SetThreshold(85)
		a := item("one")
		a.Provider = tc.provider
		p.Upsert(a)
		a, _ = p.ByID(a.ID)
		p.ObserveWindows(a, false, time.Now(), []Window{{tc.label, 91, time.Now().Add(time.Hour)}})
		q := RouteQuery{PublicModel: tc.model}
		if _, ok := p.Pick(q); ok || p.Diagnose(q)[0].Reason != "reserve" {
			t.Fatal(tc)
		}
		if _, ok := p.Pick(RouteQuery{PublicModel: "claude-opus-4"}); !ok {
			t.Fatal("unrelated model blocked")
		}
		a, _ = p.ByID(a.ID)
		a.Binding++
		p.Upsert(a)
		if _, ok := p.Pick(q); !ok {
			t.Fatal("reserve transferred to replacement")
		}
	}
}
