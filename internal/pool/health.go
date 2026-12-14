package pool

import (
	"slices"
	"sort"
	"strings"
	"time"
)

// MarkOK records a successful request.
//
// Success clears the account-wide ladder AND the ladder for that specific
// model. Clearing only the account-wide one would leave a model permanently
// penalised by an earlier bad streak even after it started working again.
func (p *Pool) MarkOK(id, model string) {
	p.markOK(id, model, 0, false, 0, 0)
}

// MarkOKAtVersion 只在请求发出后的健康状态未变化时清除故障。
// 较早请求迟到的成功仍可证明模型可用，但不能撤销后来观察到的冷却。
func (p *Pool) MarkOKAtVersion(id, model string, version uint64) {
	p.markOK(id, model, version, true, 0, 0)
}

// 请求结果只能改变原来的账号实例，不能影响删除后重建的同名账号。
func (p *Pool) MarkAttemptOK(item Item, model string) {
	p.markOK(item.ID, model, item.StateVersion, true, item.RuntimeEpoch, item.CredentialRevision)
}

func (p *Pool) markOK(id, model string, version uint64, guardVersion bool, epoch, credentialRevision uint64) {
	p.mu.Lock()
	idx, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return
	}
	item := &p.items[idx]
	if epoch > 0 && item.RuntimeEpoch != epoch {
		p.mu.Unlock()
		return
	}
	if epoch > 0 && item.CredentialRevision != credentialRevision {
		p.mu.Unlock()
		return
	}
	clearHealth := !guardVersion || item.StateVersion == version
	changed := false
	if clearHealth {
		// 成功请求才标记已验证；迟到结果不能覆盖后续故障或新凭证的状态。
		changed = item.LastError != "" || item.LastKind != "" || item.BackoffLevel != 0 || !item.DownUntil.IsZero()
		if item.Ready == nil || !*item.Ready {
			ready := true
			item.Ready = &ready
			changed = true
		}
		item.LastError = ""
		item.LastKind = ""
		item.BackoffLevel = 0
		item.DownUntil = time.Time{}
	}
	item.StateVersion++

	if want := routeModel(model); want != "" {
		if clearHealth {
			before := len(item.ModelDownUntil) + len(item.ModelBackoff) + len(item.ModelLastKind)
			delete(item.ModelDownUntil, want)
			delete(item.ModelBackoff, want)
			delete(item.ModelLastKind, want)
			changed = changed || before != len(item.ModelDownUntil)+len(item.ModelBackoff)+len(item.ModelLastKind)
		}
		if !itemHasProvenModel(*item, want) {
			item.ProvenModels = append(item.ProvenModels, want)
			changed = true
		}
	}

	// Keep StateVersion advancing for late-result guards even when the
	// persisted fields did not change. Avoid cloning the catalog on each hit.
	if !changed || p.observer == nil {
		p.mu.Unlock()
		return
	}
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
}

// MarkClassified applies a classified failure to an account.
//
// The three-way split is the core of the failure policy:
//
//   - Cooldown == 0  → the account is healthy, record nothing durable
//     (invalid_request, model_not_available).
//   - Model != ""    → cool only that model, leaving the account usable for
//     its other models.
//   - otherwise      → cool the account and climb the account-wide ladder.
func (p *Pool) MarkClassified(id string, c Classified, breakerThreshold int) {
	p.markClassified(id, c, breakerThreshold, 0, 0)
}

func (p *Pool) MarkAttemptClassified(item Item, c Classified, breakerThreshold int) {
	p.markClassified(item.ID, c, breakerThreshold, item.RuntimeEpoch, item.CredentialRevision)
}

func (p *Pool) markClassified(id string, c Classified, breakerThreshold int, epoch, credentialRevision uint64) {
	p.mu.Lock()
	idx, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return
	}
	item := &p.items[idx]
	if epoch > 0 && item.RuntimeEpoch != epoch {
		p.mu.Unlock()
		return
	}
	if epoch > 0 && item.CredentialRevision != credentialRevision {
		p.mu.Unlock()
		return
	}

	// Capture the previous kind BEFORE overwriting it: the ladder must only
	// climb when the same failure kind repeats, so the comparison below needs
	// the old value. Reading it after the assignment would always compare the
	// kind against itself and the ladder would climb on every failure
	// regardless of cause.
	previousKind := item.LastKind

	modelKey := routeModel(c.Model)
	if modelKey != "" && c.Cooldown > 0 {
		if _, tracked := item.ModelBackoff[modelKey]; !tracked && len(item.ModelBackoff) >= MaxModelFailureStates {
			// 不丢弃尚未恢复的冷却；新模型故障改按账号范围处理。
			modelKey = ""
		}
	}

	// A zero cooldown means "healthy account, bad request". Recording a
	// cooldown here would take a working account out of rotation for reasons
	// that another account cannot fix either.
	if c.Cooldown <= 0 {
		// 零冷却的请求侧错误不能打断账号已有的连续故障退避计数。
		if item.BackoffLevel == 0 {
			item.LastError = c.Message
			item.LastKind = c.Kind
		}
		item.StateVersion++
		// 无效请求不创建模型退避记录，避免任意名称长期占用内存。
		snapshot := item.Clone()
		p.mu.Unlock()
		p.notify(snapshot)
		return
	}

	item.LastError = c.Message
	item.LastKind = c.Kind
	item.StateVersion++

	cooldown := c.Cooldown

	if modelKey != "" {
		// Model-scoped cooldown. Only a REPEAT of the same kind climbs the
		// ladder, and the comparison is per model so unrelated failures on
		// other models cannot inflate it.
		if item.ModelDownUntil == nil {
			item.ModelDownUntil = map[string]time.Time{}
		}
		if item.ModelBackoff == nil {
			item.ModelBackoff = map[string]int{}
		}
		if item.ModelLastKind == nil {
			item.ModelLastKind = map[string]string{}
		}
		previousKind := item.ModelLastKind[modelKey]
		level := item.ModelBackoff[modelKey]
		if previousKind != c.Kind {
			// A new failure kind for this model restarts its ladder, so an
			// unrelated earlier streak cannot inflate this cooldown.
			level = 0
		}
		escalated, failures := p.failureCooldown(c, level, breakerThreshold)
		deadline := time.Now().Add(escalated)
		if deadline.After(item.ModelDownUntil[modelKey]) {
			item.ModelDownUntil[modelKey] = deadline
		}
		item.ModelBackoff[modelKey] = failures
		item.ModelLastKind[modelKey] = c.Kind

		// A model-scoped quota exhaustion is different: the whole account's
		// allowance is typically gone, so cool the account too rather than
		// letting other models hammer a dead account.
		if c.Kind == KindQuota && item.QuotaScope != "model" {
			deadline := time.Now().Add(cooldown)
			if deadline.After(item.DownUntil) {
				item.DownUntil = deadline
			}
		}

		var groupSnapshots []Item
		if c.Kind == KindQuota {
			groupSnapshots = p.coolQuotaGroupLocked(*item, item.DownUntil)
		}
		snapshot := item.Clone()
		p.mu.Unlock()
		p.notify(snapshot)
		for _, peer := range groupSnapshots {
			p.notify(peer)
		}
		return
	}

	// Account-wide cooldown.
	level := item.BackoffLevel
	if previousKind != "" && previousKind != c.Kind {
		// Kind changed: this is a new failure mode, so restart the ladder
		// rather than inheriting the previous streak's length.
		level = 0
	}
	escalated, failures := p.failureCooldown(c, level, breakerThreshold)
	deadline := time.Now().Add(escalated)
	if deadline.After(item.DownUntil) {
		item.DownUntil = deadline
	}
	item.BackoffLevel = failures

	var groupSnapshots []Item
	if c.Kind == KindQuota {
		groupSnapshots = p.coolQuotaGroupLocked(*item, item.DownUntil)
	}
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
	for _, peer := range groupSnapshots {
		p.notify(peer)
	}
}

// SetBreakerCooldown 接入配置中的退避基数和上限，不使用跨实例全局变量。
func (p *Pool) SetBreakerCooldown(base, maximum time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if base > 0 {
		p.breakerBase = base
	}
	if maximum > 0 {
		p.breakerMax = maximum
	}
	if p.breakerBase > p.breakerMax {
		p.breakerBase = p.breakerMax
	}
}

// 阈值前只按错误类型冷却；达到阈值后才从配置基数开始翻倍。
// 额度按恢复时间处理，不参与指数退避。乘法前检查上限，防止溢出。
func (p *Pool) failureCooldown(c Classified, previous, threshold int) (time.Duration, int) {
	if threshold < 1 {
		threshold = 1
	}
	failures := previous + 1
	if previous < 0 {
		failures = 1
	}
	if failures > threshold+backoffMaxLevel {
		failures = threshold + backoffMaxLevel
	}
	if c.Kind == KindQuota || failures < threshold {
		return c.Cooldown, failures
	}
	duration := p.breakerBase
	for step := 0; step < failures-threshold; step++ {
		if duration >= p.breakerMax/2 {
			duration = p.breakerMax
			break
		}
		duration *= 2
	}
	if duration > p.breakerMax {
		duration = p.breakerMax
	}
	// 上游要求更长的等待时保留它，分类器已负责钳制不可信提示。
	if duration < c.Cooldown {
		duration = c.Cooldown
	}
	return duration, failures
}

// MarkDown applies a raw cooldown without classification. It exists for
// transport-level failures where no HTTP response is available at all.
func (p *Pool) MarkDown(id string, d time.Duration, errMsg string) {
	p.mu.Lock()
	idx, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return
	}
	item := &p.items[idx]
	item.LastError = errMsg
	item.LastKind = KindUnavailable
	if d > 0 {
		item.DownUntil = time.Now().Add(d)
	}
	item.StateVersion++
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
}

// CooldownScope reports the map key a cooldown occupies for this account and
// model: the model ID when the cooldown is model-scoped, else "" for the
// account-wide scope. Tests use it to assert isolation.
func (p *Pool) CooldownScope(item Item, publicModel string) string {
	now := time.Now()
	want := routeModel(publicModel)
	if !itemDown(item, now) && item.modelReserve(want).After(now) {
		return want
	}
	if want == "" || item.ModelDownUntil == nil {
		return ""
	}
	until, ok := item.ModelDownUntil[want]
	if !ok || !until.After(now) {
		return ""
	}
	if itemDown(item, now) {
		// The account is cooling too, so the effective scope is the account.
		return ""
	}
	return want
}

// RetryAfter reports how long until this account is routable for this model.
func (p *Pool) RetryAfter(item Item, publicModel string) time.Duration {
	now := time.Now()
	resume := resumeAt(item, RouteQuery{PublicModel: publicModel})
	if resume.IsZero() || !resume.After(now) {
		return 0
	}
	return resume.Sub(now)
}

// MergeHealth folds executor-reported runtime state into an account without
// touching configuration or cooldown state.
func (p *Pool) MergeHealth(id string, ready *bool, inFlight int, lastError string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return
	}
	item := &p.items[idx]
	if ready != nil {
		value := *ready
		item.Ready = &value
	}
	item.InFlight = inFlight
	if lastError != "" {
		item.LastError = lastError
	}
	item.StateVersion++
}

// Acquire increments the in-flight counter, reporting whether the account had
// capacity. It is the admission control that keeps a single account from being
// stampeded by concurrent requests.
//
// Release must be called exactly once per successful Acquire.
func (p *Pool) Acquire(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return false
	}
	item := &p.items[idx]
	if !item.Enabled || item.CredentialRevoked || (item.Ready != nil && !*item.Ready) || itemDown(*item, time.Now()) || itemSaturated(*item) {
		return false
	}
	item.InFlight++
	return true
}

// AcquireTarget 原子获取指定账号和其健康版本，避免人工检查被调度到其他账号。
// 检查可越过旧故障，但仍遵守并发上限，也不会修改人工启停状态。
func (p *Pool) AcquireTarget(id, model string, probe bool) PickResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return PickResult{Reason: ReasonNoAccounts}
	}
	item := &p.items[idx]
	if item.CredentialRevoked {
		return PickResult{Reason: ReasonNoAccounts}
	}
	if !probe {
		if !item.Enabled || (item.Ready != nil && !*item.Ready) {
			return PickResult{Reason: ReasonNoAccounts}
		}
		if until := resumeAt(*item, RouteQuery{PublicModel: model}); until.After(time.Now()) {
			return PickResult{Reason: ReasonAllCooling, RetryAt: until}
		}
	}
	if itemSaturated(*item) {
		return PickResult{Reason: ReasonAllSaturated}
	}
	item.InFlight++
	return PickResult{Item: item.Clone(), OK: true}
}

// Release decrements the in-flight counter.
func (p *Pool) Release(id string) {
	p.release(id, 0)
}

// ReleaseItem 防止旧请求归还名额时误减新建账号的并发数。
func (p *Pool) ReleaseItem(item Item) {
	p.release(item.ID, item.RuntimeEpoch)
}

func (p *Pool) release(id string, epoch uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return
	}
	if p.items[idx].InFlight > 0 {
		if epoch > 0 && p.items[idx].RuntimeEpoch != epoch {
			return
		}
		p.items[idx].InFlight--
	}
}

// SweepExpired clears cooldowns that have elapsed.
//
// 清除已过期的期限并通知持久化；模型失败计数另有固定容量，成功后清除。
func (p *Pool) SweepExpired(now time.Time) []string {
	p.mu.Lock()

	var resumed []string
	var snapshots []Item
	for i := range p.items {
		item := &p.items[i]
		changed := false
		if !item.GroupDownUntil.IsZero() && !item.GroupDownUntil.After(now) {
			item.GroupDownUntil = time.Time{}
			changed = true
		}

		if !item.DownUntil.IsZero() && !item.DownUntil.After(now) {
			item.DownUntil = time.Time{}
			changed = true
		}
		for model, until := range item.ModelDownUntil {
			if !until.After(now) {
				delete(item.ModelDownUntil, model)
				// 等待结束不代表请求成功；保留失败计数，让下一次同类失败能触发阈值。
				changed = true
			}
		}
		if changed {
			item.StateVersion++
			snapshots = append(snapshots, item.Clone())
			if !itemDown(*item, now) && !p.modelHasCooldown(item, now) {
				resumed = append(resumed, item.ID)
			}
		}
	}
	p.mu.Unlock()
	// 冷却清扫也要更新持久化状态；回调必须在锁外执行。
	for _, snapshot := range snapshots {
		p.notify(snapshot)
	}
	return resumed
}

func (p *Pool) modelHasCooldown(item *Item, now time.Time) bool {
	for _, until := range item.ModelDownUntil {
		if until.After(now) {
			return true
		}
	}
	return false
}

// MergeModels installs a fresh catalog snapshot.
//
// Proven models are unioned in: an upstream catalog snapshot can omit a model
// that is demonstrably being served, and dropping it would strand that route.
func (p *Pool) MergeModels(id string, models []string) {
	p.mergeModels(id, nil, models)
}

// Directory responses from before a reauthorization belong to the old account.
func (p *Pool) MergeModelsForBinding(id string, binding uint64, models []string) {
	p.mergeModels(id, &binding, models)
}

func (p *Pool) mergeModels(id string, binding *uint64, models []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return
	}
	item := &p.items[idx]
	if item.CredentialRevoked || (binding != nil && item.Binding != *binding) {
		return
	}
	merged := make([]string, 0, len(models)+len(item.ProvenModels))
	seen := map[string]struct{}{}
	for _, m := range models {
		key := CanonicalModelID(m)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, m)
	}
	for _, m := range item.ProvenModels {
		key := CanonicalModelID(m)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, m)
	}
	item.Models = merged
	item.catalogIndex = seen
	item.ModelsAt = time.Now()
	item.StateVersion++
}

// SetConfiguredModels 覆盖手动配置的账号模型清单，并剔除不再保留的已验证型号。
func (p *Pool) SetConfiguredModels(id string, models []string) {
	p.mu.Lock()
	idx, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return
	}
	item := &p.items[idx]
	cleaned := make([]string, 0, len(models))
	seen := map[string]struct{}{}
	for _, m := range models {
		trimmed := strings.TrimSpace(m)
		key := CanonicalModelID(trimmed)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) > 0 && len(item.ProvenModels) > 0 {
		kept := make([]string, 0, len(item.ProvenModels))
		for _, proven := range item.ProvenModels {
			if _, allowed := seen[CanonicalModelID(proven)]; allowed {
				kept = append(kept, proven)
			}
		}
		item.ProvenModels = kept
	} else if len(cleaned) == 0 {
		item.ProvenModels = nil
	}
	item.Models = cleaned
	item.catalogIndex = seen
	item.ModelsAt = time.Now()
	item.StateVersion++
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
}

// SyncFromStore reconciles the pool with the persisted account list.
//
// Accounts missing from the store are removed. Existing entries keep their
// runtime health (cooldowns, ladders, proven models) because Upsert preserves
// those fields; without that, every config refresh would silently clear an
// active cooldown and re-hammer a dead account.
func (p *Pool) SyncFromStore(items []Item) {
	// Sort indices, never mutate or reorder the caller's slice. Build indexes
	// outside the scheduling lock and share identical consecutive catalogs.
	order := make([]int, len(items))
	want := make(map[string]struct{}, len(items))
	for i := range items {
		order[i] = i
		want[items[i].ID] = struct{}{}
	}
	sort.SliceStable(order, func(i, j int) bool { return items[order[i]].ID < items[order[j]].ID })
	indexes := make([]map[string]struct{}, len(items))
	for i := range items {
		if items[i].Models == nil {
			continue
		}
		if i > 0 && indexes[i-1] != nil && slices.Equal(items[i-1].Models, items[i].Models) {
			indexes[i] = indexes[i-1]
			continue
		}
		it := items[i]
		it.catalogIndex = nil
		it.indexCatalog()
		indexes[i] = it.catalogIndex
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Compact deleted rows once instead of repeatedly shifting the full slice.
	retained := p.items[:0]
	for i := range p.items {
		it := &p.items[i]
		if _, ok := want[it.ID]; !ok {
			delete(p.indexed, it.ID)
			p.dropRotationCursor(it.ID)
			continue
		}
		p.indexed[it.ID] = len(retained)
		retained = append(retained, *it)
	}
	clear(p.items[len(retained):])
	p.items = retained
	if len(p.items) == 0 {
		p.resetCursorsLocked()
	}
	if cap(p.items) < len(want) {
		p.items = slices.Grow(p.items, len(want)-len(p.items))
	}
	for _, i := range order {
		it := items[i]
		it.catalogIndex = indexes[i]
		p.upsertLocked(it)
	}
	// Propagate the latest deadline to every peer regardless of row order.
	type group struct{ provider, region, name string }
	deadlines := map[group]time.Time{}
	for i := range p.items {
		it := &p.items[i]
		if it.QuotaScope != "shared" || it.QuotaGroup == "" {
			continue
		}
		k := group{it.Provider, it.Region, it.QuotaGroup}
		if it.GroupDownUntil.After(deadlines[k]) {
			deadlines[k] = it.GroupDownUntil
		}
	}
	if len(deadlines) > 0 {
		for i := range p.items {
			it := &p.items[i]
			if it.QuotaScope == "shared" && it.QuotaGroup != "" {
				it.GroupDownUntil = deadlines[group{it.Provider, it.Region, it.QuotaGroup}]
			}
		}
	}
}

// Snapshot renders the pool for the admin API.
func (p *Pool) Snapshot() []map[string]any {
	items := p.Items()
	now := time.Now()
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry := map[string]any{
			"id":               item.ID,
			"name":             item.Name,
			"provider":         item.Provider,
			"region":           item.Region,
			"enabled":          item.Enabled,
			"weight":           item.Weight,
			"priority":         item.Priority,
			"in_flight":        item.InFlight,
			"max_inflight":     item.MaxInflight,
			"backoff_level":    item.BackoffLevel,
			"last_error":       item.LastError,
			"last_error_kind":  item.LastKind,
			"models":           item.Models,
			"models_at":        item.ModelsAt,
			"proven_models":    item.ProvenModels,
			"down":             itemDown(item, now),
			"quota_group":      item.QuotaGroup,
			"quota_expires_at": item.QuotaExpiresAt,
		}
		if item.CredentialRevoked {
			entry["ready"] = false
			entry["credential_revoked"] = true
		} else if item.Ready != nil {
			entry["ready"] = *item.Ready
		}
		if deadline := item.AccountDownUntil(); deadline.After(now) {
			entry["cooldown_until"] = deadline
			entry["retry_after_seconds"] = int(deadline.Sub(now).Seconds())
		}
		// Surface only models still cooling, which is what an operator
		// actually needs to explain "why is this model failing".
		cooling := map[string]string{}
		for model, until := range item.ModelDownUntil {
			if until.After(now) {
				cooling[model] = until.UTC().Format(time.RFC3339)
			}
		}
		if len(cooling) > 0 {
			entry["model_cooldowns"] = cooling
		}
		out = append(out, entry)
	}
	return out
}

// ParseModelList splits a comma or whitespace separated model list, which is
// how operator-provided catalogs are usually expressed.
func ParseModelList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
