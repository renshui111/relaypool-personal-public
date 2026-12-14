package pool

import (
	"math"
	"strings"
	"time"
)

const StrategyAdaptive = "adaptive"

type Quality struct {
	Samples   int       `json:"samples"`
	ErrorRate float64   `json:"error_rate"`
	WaitMS    float64   `json:"wait_ms"`
	Updated   time.Time `json:"updated_at"`
}

func (p *Pool) ObserveQuality(it Item, elapsed time.Duration, success bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, ok := p.indexed[it.ID]
	if !ok {
		return
	}
	row := &p.items[n]
	if it.RuntimeEpoch != row.RuntimeEpoch || it.Binding != row.Binding {
		return
	}
	q := &row.Quality
	now := time.Now()
	if now.Sub(q.Updated) > 30*time.Minute {
		*q = Quality{}
	}
	q.Samples++
	alpha := math.Max(.15, 1/float64(q.Samples))
	failed := 1.
	if success {
		failed = 0
	}
	q.ErrorRate += (failed - q.ErrorRate) * alpha
	q.WaitMS += (min(60000., float64(elapsed.Milliseconds())) - q.WaitMS) * alpha
	q.Updated = now
}

// Use smooth weighted rotation to keep sampling degraded accounts after recovery.
func adaptiveWeight(item Item, now time.Time) int {
	w := float64(itemWeight(item)) * 100
	load := float64(item.InFlight) / float64(max(1, item.MaxInflight))
	w /= 1 + 2*load
	q := item.Quality
	if q.Samples >= 3 && now.Sub(q.Updated) < 30*time.Minute {
		w *= (1 - .9*q.ErrorRate) / (1 + math.Min(3, q.WaitMS/2500))
	}
	return max(1, int(math.Round(w)))
}

type Window struct {
	Label string
	Used  float64
	Until time.Time
}
type Snapshot struct {
	threshold int
	At        time.Time
	Windows   []Window
}

func (p *Pool) SetThreshold(percent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if percent < 0 || percent > 100 {
		return
	}
	p.threshold = percent
	for n := range p.items {
		p.items[n].recompute(percent)
	}
}
func (p *Pool) Threshold() int { p.mu.Lock(); defer p.mu.Unlock(); return p.threshold }

// A quota hold is independent from a failed request or an operator's disable.
func (p *Pool) ObserveWindows(it Item, header bool, at time.Time, windows []Window) {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[it.ID]
	if !ok || len(windows) == 0 || at.IsZero() {
		return
	}
	row := &p.items[idx]
	if it.Binding != row.Binding || it.RuntimeEpoch != row.RuntimeEpoch {
		return
	}
	dest := &row.planWindow
	if header {
		dest = &row.headerWindow
	}
	if at.Before(dest.At) {
		return
	}
	// Header responses can carry just one of several active limits.
	merged := make([]Window, 0, 8)
	for _, v := range windows {
		if v.Label != "" && v.Used >= 0 && v.Used <= 100 && v.Until.After(at) && v.Until.Sub(at) <= 32*24*time.Hour {
			merged = append(merged, v)
		}
		if len(merged) == 16 {
			break
		}
	}
	if len(merged) == 0 {
		return
	}
	if header {
	outer:
		for _, old := range dest.Windows {
			if !old.Until.After(at) || len(merged) >= 16 {
				continue
			}
			for _, v := range merged {
				if v.Label == old.Label {
					continue outer
				}
			}
			merged = append(merged, old)
		}
	}
	*dest = Snapshot{At: at, Windows: merged}
	row.recompute(p.threshold)
}
func (i *Item) recompute(percent int) {
	i.planWindow.threshold = percent
	i.ReserveUntil = time.Time{}
	i.ReserveLabel = ""
	if percent == 0 {
		return
	}
	for _, s := range []Snapshot{i.headerWindow, i.planWindow} {
		for _, v := range s.Windows {
			if scopedWindow(i.Provider, v.Label) == "" && v.Used >= float64(percent) && v.Until.After(i.ReserveUntil) {
				i.ReserveUntil = v.Until
				i.ReserveLabel = v.Label
			}
		}
	}
}

func scopedWindow(family, label string) string {
	if family == "antigravity" {
		return label
	}
	if family == "claude" && (strings.HasPrefix(label, "Sonnet ") || strings.HasPrefix(label, "Opus ")) {
		return strings.ToLower(strings.Fields(label)[0])
	}
	return ""
}
func (i Item) modelReserve(model string) time.Time {
	var until time.Time
	if i.planWindow.threshold == 0 || model == "" {
		return until
	}
	for _, v := range i.planWindow.Windows {
		scope := scopedWindow(i.Provider, v.Label)
		if scope == "" || v.Used < float64(i.planWindow.threshold) {
			continue
		}
		matches := scope == model
		if i.Provider == "claude" {
			matches = strings.Contains(strings.ToLower(model), scope)
		}
		if matches && v.Until.After(until) {
			until = v.Until
		}
	}
	return until
}

type Diagnosis struct {
	ID     string    `json:"id"`
	Reason string    `json:"reason"`
	Until  time.Time `json:"until,omitzero"`
	Weight int       `json:"effective_weight"`
}

func (p *Pool) Diagnose(q RouteQuery) []Diagnosis {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	out := []Diagnosis{}
	priority := 0
	ready := false
	for _, it := range p.items {
		tmp := it
		tmp.Enabled = true
		tmp.CredentialRevoked = false
		tmp.Ready = nil
		if !routeMatches(tmp, q) {
			continue
		}
		row := Diagnosis{ID: it.ID, Weight: itemWeight(it)}
		if p.strategy == StrategyAdaptive {
			row.Weight = adaptiveWeight(it, now)
		}
		switch {
		case !it.Enabled:
			row.Reason = "disabled"
		case it.CredentialRevoked:
			row.Reason = "credential_revoked"
		case it.Ready != nil && !*it.Ready:
			row.Reason = "not_ready"
		case !itemCouldServeModel(it, q.PublicModel):
			row.Reason = "model_missing"
		case resumeAt(it, q).After(now):
			row.Until = resumeAt(it, q)
			row.Reason = "cooldown"
			if row.Until.Equal(it.ReserveUntil) || row.Until.Equal(it.modelReserve(routeModel(q.PublicModel))) {
				row.Reason = "reserve"
			}
		case itemSaturated(it):
			row.Reason = "saturated"
		default:
			row.Reason = "candidate"
			if !ready || it.Priority > priority {
				priority = it.Priority
				ready = true
			}
		}
		out = append(out, row)
	}
	for n, v := range out {
		if v.Reason == "candidate" && p.items[p.indexed[v.ID]].Priority < priority {
			out[n].Reason = "standby"
		}
	}
	return out
}
