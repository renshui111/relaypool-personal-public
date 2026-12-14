package muse

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// The device key exchange can include an optional subscription reading. Only
// retain numerical measurements and their timestamp, never the device grant.
type loginUsage struct {
	At     time.Time    `json:"observed_at"`
	Window *usageWindow `json:"window,omitempty"`
	Weekly *usageWindow `json:"weekly,omitempty"`
}

type usageWindow struct {
	Used  *float64 `json:"used_percent"`
	Reset int64    `json:"resets_at,omitempty"`
}

func parseLoginUsage(raw json.RawMessage, now time.Time) *loginUsage {
	var u loginUsage
	if json.Unmarshal(raw, &u) != nil {
		return nil
	}
	u.At = now.UTC()
	if len(u.amounts(now)) == 0 {
		return nil
	}
	return &u
}

func (u *loginUsage) amounts(now time.Time) []provider.QuotaAmount {
	if u == nil || u.At.IsZero() || now.Before(u.At) || now.Sub(u.At) >= 15*time.Minute {
		return nil
	}
	var out []provider.QuotaAmount
	for i, w := range []*usageWindow{u.Window, u.Weekly} {
		if w == nil || w.Used == nil || *w.Used < 0 || *w.Used > 100 {
			continue
		}
		var reset time.Time
		if w.Reset > 0 {
			reset = time.Unix(w.Reset, 0).UTC()
			if w.Reset > 100000000000 {
				reset = time.UnixMilli(w.Reset).UTC()
			}
			if !reset.After(now) || reset.After(now.Add(32*24*time.Hour)) {
				continue
			}
		}
		v := percentAmount([]string{"Muse Code 滚动窗口", "Muse Code 每周额度"}[i], *w.Used)
		v.ResetAt = reset
		out = append(out, v)
	}
	return out
}

func percentAmount(label string, used float64) provider.QuotaAmount {
	total, left := 100., 100-used
	return provider.QuotaAmount{Label: label, Unit: "%", Used: &used, Total: &total, Remaining: &left}
}

func codeQuota(cred provider.Credential, now time.Time) provider.QuotaSnapshot {
	var doc struct {
		Usage *loginUsage `json:"muse_usage"`
	}
	_ = json.Unmarshal(cred.Raw, &doc)
	amounts := doc.Usage.amounts(now)
	if len(amounts) == 0 {
		return provider.QuotaSnapshot{State: "unknown", Message: "Muse Code 暂无近期授权用量，模型密钥不提供实时订阅余额"}
	}
	until := doc.Usage.At.Add(15 * time.Minute)
	for _, v := range amounts {
		if !v.ResetAt.IsZero() && v.ResetAt.Before(until) {
			until = v.ResetAt
		}
	}
	return provider.QuotaSnapshot{State: "ok", Amounts: amounts, CheckedAt: doc.Usage.At, ValidUntil: until, Message: fmt.Sprintf("Muse Code 授权时的用量快照（%s），有效期最多 15 分钟", doc.Usage.At.Format(time.RFC3339))}
}

func (c *Client) SupportsQuota() bool { return c.Family() == code || c.Client.SupportsQuota() }
