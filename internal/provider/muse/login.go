// Package muse integrates client login without a listening bridge process.
// Existing bridge API key accounts still use the compatible transport.
package muse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
)

const code = "muse-code"
const app = "muse-app"

var profileID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var ErrFailed = errors.New("Muse 授权失败")

type Client struct {
	*compatible.Client
	root, site, metaBase string
	direct               *compatible.Client
	proxyURL             string
	headlessLogin        bool
	*clientState
}

// All transports belonging to one family share the login limit, browser
// profile locks, job ownership and shutdown. No HTTP clients are shared.
type clientState struct {
	ctx     context.Context
	stop    context.CancelFunc
	mu      sync.Mutex
	pending map[string]*attempt
	locks   map[string]*profileLock
	install sync.Mutex
	jobs    map[string]*videoJob
	wg      sync.WaitGroup
}
type attempt struct {
	cancel         context.CancelFunc
	done           chan struct{}
	raw            []byte
	err            error
	progress, link string
	usage          *loginUsage
	mu             sync.Mutex
}

func (a *attempt) report(msg string) { a.mu.Lock(); a.progress = msg; a.mu.Unlock() }
func New(base *compatible.Client, data string, cfg compatible.Config) *Client {
	ctx, stop := context.WithCancel(context.Background())
	return &Client{
		Client:   base,
		root:     filepath.Join(data, "muse"),
		site:     "https://muse.ai",
		metaBase: "https://api.meta.ai/v1",
		direct:   compatible.NewFor("muse", "https://api.meta.ai/v1", cfg),
		proxyURL: cfg.ProxyURL,
		clientState: &clientState{ctx: ctx, stop: stop,
			pending: map[string]*attempt{},
			locks:   map[string]*profileLock{},
			jobs:    map[string]*videoJob{}},
	}
}
func (c *Client) Routed(base *compatible.Client, cfg compatible.Config) *Client {
	return &Client{Client: base, root: c.root, site: c.site, metaBase: c.metaBase, clientState: c.clientState, proxyURL: cfg.ProxyURL, headlessLogin: c.headlessLogin, direct: compatible.NewFor("muse", c.metaBase, cfg)}
}

func (c *Client) Close() {
	c.stop()
	c.mu.Lock()
	var unfinished []string
	for id, a := range c.pending {
		unfinished = append(unfinished, id)
		delete(c.pending, id)
		a.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
	if c.Family() == app {
		for _, id := range unfinished {
			c.Forget(id)
		}
	}
}
func newID() string { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func (c *Client) BeginBrowserLogin(ctx context.Context, o provider.BrowserLoginOptions) (*provider.BrowserLoginSession, error) {
	if o.Region != "global" {
		return nil, errors.New("Muse 仅支持国际站")
	}
	if len(o.Models) > 256 {
		return nil, errors.New("型号过多")
	}
	for _, m := range o.Models {
		if strings.TrimSpace(m) == "" || len(m) > 256 || strings.ContainsAny(m, "\r\n\x00") {
			return nil, errors.New("无效型号")
		}
	}
	id := newID()[:32]
	entry := "https://dev.meta.ai/docs/muse-code/auth"
	if c.Family() == app {
		entry = c.site
		o.Models = []string{"muse-chat", "muse-image", "muse-video"}
	}
	deadline := time.Now().Add(15 * time.Minute)
	run, cancel := context.WithDeadline(c.ctx, deadline)
	a := &attempt{cancel: cancel, done: make(chan struct{})}
	c.mu.Lock()
	if c.ctx.Err() != nil || len(c.pending) >= 3 {
		c.mu.Unlock()
		cancel()
		return nil, errors.New("请先完成或取消已有 Muse 登录")
	}
	c.pending[id] = a
	c.wg.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.wg.Done()
		defer close(a.done)
		defer cancel()
		if c.Family() == app {
			a.raw, a.err = c.loginApp(run, id, o, a)
		} else {
			a.raw, a.err = c.loginCode(run, o, a)
		}
	}()
	return &provider.BrowserLoginSession{Family: c.Family(), Region: "global", State: id, AuthURL: entry, Mode: "local_browser", Options: o, ExpiresAt: deadline, PollInterval: 2 * time.Second}, nil
}
func (c *Client) PollBrowserLogin(ctx context.Context, s *provider.BrowserLoginSession) ([]byte, bool, error) {
	c.mu.Lock()
	a := c.pending[s.State]
	c.mu.Unlock()
	if a == nil {
		return nil, false, ErrFailed
	}
	select {
	case <-a.done:
		if a.err != nil {
			return nil, false, errors.Join(ErrFailed, a.err)
		}
		return a.raw, true, nil
	default:
		a.mu.Lock()
		s.Progress = a.progress
		s.LoginLink = a.link
		a.mu.Unlock()
		return nil, false, nil
	}
}
func (c *Client) CompleteBrowserLogin(context.Context, *provider.BrowserLoginSession, string) ([]byte, error) {
	return nil, provider.ErrUnsupported
}
func (c *Client) EndLogin(s *provider.BrowserLoginSession, saved bool) {
	c.mu.Lock()
	a := c.pending[s.State]
	delete(c.pending, s.State)
	c.mu.Unlock()
	if a == nil {
		return
	}
	a.cancel()
	<-a.done
	if !saved && c.Family() == app {
		c.Forget(s.State)
	}
}

// ProfileBusy includes video work, which outlives the HTTP submission.
func (c *Client) ProfileBusy(id string) bool {
	if !profileID.MatchString(id) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if g := c.locks[id]; g != nil && len(g.busy) > 0 {
		return true
	}
	for _, job := range c.jobs {
		if job.owner == id && job.status == "pending" {
			return true
		}
	}
	return false
}
func (c *Client) Forget(id string) {
	if !profileID.MatchString(id) {
		return
	}
	// The only removable paths are random, single-component profile names
	// inside the dedicated Muse directory.
	c.mu.Lock()
	for key, j := range c.jobs {
		if j.owner == id {
			j.cancel()
			delete(c.jobs, key)
		}
	}
	guard := c.profileLockLocked(id)
	guard.cancel()
	c.mu.Unlock()
	guard.busy <- struct{}{}
	defer func() {
		c.mu.Lock()
		if c.locks[id] == guard {
			delete(c.locks, id)
		}
		c.mu.Unlock()
		<-guard.busy
	}()
	if err := removeClosedProfile(filepath.Join(c.root, "profiles", id), time.Sleep); err != nil {
		// Avoid exposing the profile name or local paths in the log.
		log.Print("muse: browser profile cleanup failed after retries")
	}
}

// A Chromium child may finish writing cache files after its parent exits.
// Hold the per-profile lock through a quiet interval even after RemoveAll
// succeeds. Only retry the already validated, abandoned profile.
func removeClosedProfile(path string, wait func(time.Duration)) error {
	for _, delay := range [...]time.Duration{200 * time.Millisecond, 300 * time.Millisecond, 500 * time.Millisecond, 800 * time.Millisecond} {
		err := os.RemoveAll(path)
		wait(delay)
		if _, statErr := os.Lstat(path); err == nil && errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
	}
	return os.RemoveAll(path)
}

func (c *Client) DecodeCredential(raw []byte) (provider.Credential, error) {
	var stored struct {
		Profile    string `json:"muse_profile"`
		Mode       string `json:"muse_mode"`
		AutoModels bool   `json:"muse_auto_models"`
		Models     []string
	}
	if json.Unmarshal(raw, &stored) != nil {
		return provider.Credential{}, errors.New("Muse 凭证格式无效")
	}
	switch stored.Mode {
	case "":
		return c.Client.DecodeCredential(raw)
	case code:
		if c.Family() != code {
			return provider.Credential{}, provider.ErrNotReady
		}
		cred, err := c.direct.DecodeCredential(raw)
		if err != nil || cred.Field("base_url") != c.metaBase {
			return provider.Credential{}, provider.ErrNotReady
		}
		cred.Provider = code
		cred.Fields["muse_mode"] = code
		if stored.AutoModels {
			cred.Fields["muse_auto_models"] = "true"
		}
		return cred, nil
	case app:
		if c.Family() != app || !profileID.MatchString(stored.Profile) {
			return provider.Credential{}, provider.ErrNotReady
		}
		models, _ := json.Marshal([]string{"muse-chat", "muse-image", "muse-video"})
		return provider.Credential{Provider: app, Raw: raw, Fields: map[string]string{"muse_mode": app, "muse_profile": stored.Profile, "models": string(models)}}, nil
	}
	return provider.Credential{}, provider.ErrNotReady
}
func (c *Client) FetchCatalog(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, error) {
	switch cred.Field("muse_mode") {
	case code:
		return c.codeCatalog(ctx, cred)
	case app:
		var result []provider.ModelInfo
		for _, id := range []string{"muse-chat", "muse-image", "muse-video"} {
			result = append(result, provider.ModelInfo{NativeModel: id, PublicModel: id, DisplayName: id})
		}
		return result, nil
	}
	return c.Client.FetchCatalog(ctx, cred)
}
