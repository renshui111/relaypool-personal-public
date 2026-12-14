package pool

import "time"

// A rejected credential is not a cooldown. Manual cooldown clearing and
// late successes must not readmit it. Only a new credential clears the flag.
func (p *Pool) MarkCredentialRevoked(id string, binding, revision, epoch uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx, ok := p.indexed[id]
	if !ok {
		return false
	}
	item := &p.items[idx]
	if item.Binding != binding || item.CredentialRevision != revision || item.RuntimeEpoch != epoch {
		return false
	}
	item.CredentialRevoked = true
	item.StateVersion++
	return true
}

// 更换凭证后仅清除认证类故障，保留真实额度或限流，避免误清冷却。
func (p *Pool) ResetCredentialHealth(id string) {
	p.mu.Lock()
	index, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return
	}
	item := &p.items[index]
	item.Ready = nil
	item.CredentialRevoked = false
	item.CredentialRevision++
	if item.LastKind == KindAuth || item.LastKind == KindNotReady {
		item.DownUntil = time.Time{}
		item.LastError = ""
		item.LastKind = ""
		item.BackoffLevel = 0
	}
	item.StateVersion++
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
}

// ClearCooldown 由管理员主动解除账号或指定模型的冷却状态。
func (p *Pool) ClearCooldown(id, model string) bool {
	p.mu.Lock()
	index, ok := p.indexed[id]
	if !ok {
		p.mu.Unlock()
		return false
	}
	item := &p.items[index]
	var peerSnapshots []Item
	if want := routeModel(model); want != "" {
		if item.ModelDownUntil != nil {
			delete(item.ModelDownUntil, want)
		}
		if item.ModelBackoff != nil {
			delete(item.ModelBackoff, want)
		}
		if item.ModelLastKind != nil {
			delete(item.ModelLastKind, want)
		}
	} else {
		source := *item
		item.DownUntil = time.Time{}
		item.GroupDownUntil = time.Time{}
		item.BackoffLevel = 0
		item.LastError = ""
		item.LastKind = ""
		item.ModelDownUntil = nil
		item.ModelBackoff = nil
		item.ModelLastKind = nil
		if item.Ready != nil && !*item.Ready {
			item.Ready = nil
		}
		for i := range p.items {
			peer := &p.items[i]
			if peer.ID != item.ID && sameQuotaGroup(source, *peer) && !peer.GroupDownUntil.IsZero() {
				peer.GroupDownUntil = time.Time{}
				peer.StateVersion++
				peerSnapshots = append(peerSnapshots, peer.Clone())
			}
		}
	}
	item.StateVersion++
	snapshot := item.Clone()
	p.mu.Unlock()
	p.notify(snapshot)
	for _, peer := range peerSnapshots {
		p.notify(peer)
	}
	return true
}
