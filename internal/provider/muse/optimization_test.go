package muse

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
)

func TestAppUsageWindows(t *testing.T) {
	for i, body := range []string{
		"Weekly limit resets tomorrow\n12.5% used\nAdditional tokens\n0% used (2B tokens left)",
		"每周额度\n已使用 12.5%\n额外令牌\n已用 0%（剩余 20 亿令牌）",
		"每星期上限\n已用 12.5%\n額外的符元\n已使用 0%（剩餘 20\u00a0億個憑證）",
	} {
		q := parseAppUsage("owner@example.invalid\nUsage\n" + body + "\nLanguage\n88% used")
		if q.State != "ok" || len(q.Amounts) != 3 || *q.Amounts[0].Remaining != 87.5 || *q.Amounts[1].Used != 0 || *q.Amounts[2].Remaining != 2e9 {
			t.Errorf("locale %d %+v", i, q)
		}
		data, _ := json.Marshal(q)
		if strings.Contains(string(data), "owner") {
			t.Fatal("settings leaked")
		}
	}
	q := parseAppUsage("用量\n已使用 101%\n语言\n已用 30%")
	if q.State != "unknown" || len(q.Amounts) > 0 {
		t.Fatal("false balance")
	}
	q = parseAppUsage("Usage\nExtra tokens\n98% used")
	if len(q.Amounts) != 1 || q.Amounts[0].Label != "Muse App 额外令牌" {
		t.Fatal("extra tokens reported as plan")
	}
}

func TestAppKeepaliveSkipsBusyAndExternalSessions(t *testing.T) {
	c := testClient(t, app)
	id := newID()[:32]
	cred := provider.Credential{Fields: map[string]string{"muse_profile": id, "muse_mode": app}}
	c.mu.Lock()
	g := c.profileLockLocked(id)
	g.busy <- struct{}{}
	c.mu.Unlock()
	if err := c.KeepSessionAlive(t.Context(), cred); err != provider.ErrUnsupported {
		t.Fatal(err)
	}
	<-g.busy
	if err := c.KeepSessionAlive(t.Context(), cred); err != provider.ErrNotReady {
		t.Fatal("created missing profile", err)
	}
	if err := c.KeepSessionAlive(t.Context(), provider.Credential{}); err != provider.ErrUnsupported {
		t.Fatal("probed external bridge")
	}
}

func TestCodeInventoryAndAccessFailures(t *testing.T) {
	var hits atomic.Int32
	var status atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/muse-code/models" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error("wrong request", r.URL.Path)
		}
		if s := status.Load(); s != 0 {
			w.WriteHeader(int(s))
			return
		}
		io.WriteString(w, `{"data":[{"id":"muse-wonder","metadata":{"muse-code":{"tool_call":true,"reasoning":true,"limit":{"context":9192,"output":4096},"modalities":{"input":["text","image"],"output":["text"]}}}},{"id":"muse-hidden","metadata":{"muse-code":{"is_hidden":true}}},{"id":"muse-wonder"},{"id":"muse-image-2"},{"id":"muse-video-2"},{"id":"muse-spark-1.3"}]}`)
	}))
	defer up.Close()
	c := testClient(t, code)
	c.metaBase = up.URL + "/v1"
	c.direct = compatible.NewFor("muse", c.metaBase, compatible.Config{Timeout: time.Second})
	payload, err := c.verifyCodeKey(t.Context(), provider.BrowserLoginOptions{}, &attempt{}, "example")
	if err != nil {
		t.Fatal(err)
	}
	cred, err := c.DecodeCredential(payload)
	if err != nil {
		t.Fatal(err)
	}
	cred.Fields["models"] = `["stale"]`
	models, err := c.FetchCatalog(t.Context(), cred)
	if err != nil || len(models) != 2 || models[0].ContextWindow != 9192 || !models[0].Images || !models[0].Tools || !models[0].Reasoning || models[0].MaxOutput != 4096 {
		t.Fatalf("inventory: %v %v", models, err)
	}
	cred.Fields["muse_auto_models"] = "false"
	cred.Fields["models"] = `["muse-spark-1.3"]`
	models, err = c.FetchCatalog(t.Context(), cred)
	if err != nil || len(models) != 1 || models[0].NativeModel != "muse-spark-1.3" {
		t.Fatal("manual selection overwritten")
	}
	for _, s := range []int32{401, 403, 429, 503} {
		status.Store(s)
		before := hits.Load()
		if _, err = c.FetchCatalog(t.Context(), cred); err == nil || hits.Load() != before+1 {
			t.Error("unwanted retry", s)
		}
	}
}

func TestCodeLoginUsageFreshness(t *testing.T) {
	now := time.Now().UTC()
	raw := fmt.Sprintf(`{"window":{"used_percent":0,"resets_at":%d},"weekly":{"used_percent":81.5,"resets_at":%d},"email":"private"}`, now.Add(time.Minute).Unix(), now.Add(time.Hour).UnixMilli())
	payload, _ := json.Marshal(map[string]any{"muse_usage": parseLoginUsage(json.RawMessage(raw), now)})
	if strings.Contains(string(payload), "private") {
		t.Fatal("extra account data stored")
	}
	c := provider.Credential{Raw: payload}
	q := codeQuota(c, now)
	if len(q.Amounts) != 2 || *q.Amounts[0].Remaining != 100 || *q.Amounts[1].Remaining != 18.5 || !q.ValidUntil.Equal(q.Amounts[0].ResetAt) {
		t.Fatal(q)
	}
	if len(codeQuota(c, now.Add(2*time.Minute)).Amounts) != 1 || codeQuota(c, now.Add(15*time.Minute)).State != "unknown" {
		t.Fatal("expired usage shown")
	}
	if codeQuota(provider.Credential{}, now).State != "unknown" {
		t.Fatal("missing usage reported as zero")
	}
}

func TestAppForegroundCancelsOnlyProbe(t *testing.T) {
	c := testClient(t, app)
	id := newID()[:32]
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	probe, cancelProbe := context.WithCancel(ctx)
	defer cancelProbe()
	c.mu.Lock()
	guard := c.profileLockLocked(id)
	guard.probe = cancelProbe
	guard.busy <- struct{}{}
	c.mu.Unlock()
	released := make(chan struct{})
	go func() {
		defer close(released)
		<-probe.Done()
		c.mu.Lock()
		guard.probe = nil
		<-guard.busy
		c.mu.Unlock()
	}()
	// The synthetic profile does not exist. Foreground work should acquire
	// the lock and detect that immediately instead of waiting for the timeout.
	err := c.page(ctx, id, false, func(context.Context) error { t.Error("unexpected browser"); return nil })
	<-released
	if ctx.Err() != nil || err != provider.ErrNotReady || c.ProfileBusy(id) {
		t.Fatal("probe delayed foreground work", err)
	}
}
