package muse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/relaypool/relaypool/internal/provider"
)

// One private browser profile per account. No cookie import/export, system
// browser attachment, or reuse of the operator's default browser profile.
type profileLock struct {
	ctx        context.Context
	cancel     context.CancelFunc
	busy       chan struct{}
	foreground int
	probe      context.CancelFunc // guarded by clientState.mu
}

func (c *Client) profileLockLocked(id string) *profileLock {
	ch := c.locks[id]
	if ch == nil {
		ctx, stop := context.WithCancel(c.ctx)
		ch = &profileLock{ctx: ctx, cancel: stop, busy: make(chan struct{}, 1)}
		c.locks[id] = ch
	}
	return ch
}

func browserPath() string {
	if path := os.Getenv("RELAYPOOL_MUSE_BROWSER"); filepath.IsAbs(path) {
		return path
	}
	if runtime.GOOS == "windows" {
		for _, dir := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if dir == "" {
				continue
			}
			for _, bin := range []string{"Microsoft/Edge/Application/msedge.exe", "Google/Chrome/Application/chrome.exe"} {
				path := filepath.Join(dir, bin)
				if _, err := os.Stat(path); err == nil {
					return path
				}
			}
		}
	}
	return ""
}
func (c *Client) page(ctx context.Context, id string, login bool, run func(context.Context) error) error {
	return c.visitPage(ctx, id, login, false, run)
}

// KeepSessionAlive opens only a previously authorized profile. No form,
// generation, quota claim or credential write is performed by this probe.
func (c *Client) KeepSessionAlive(ctx context.Context, cred provider.Credential) error {
	if cred.Field("muse_mode") != app {
		return provider.ErrUnsupported
	}
	id := cred.Field("muse_profile")
	if c.ProfileBusy(id) {
		return provider.ErrUnsupported
	}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	return c.visitPage(ctx, id, false, true, func(tab context.Context) error { return c.ready(tab, false) })
}

func (c *Client) visitPage(ctx context.Context, id string, login, idleOnly bool, run func(context.Context) error) error {
	if !profileID.MatchString(id) {
		return provider.ErrNotReady
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c.mu.Lock()
	guard := c.profileLockLocked(id)
	if idleOnly {
		if guard.foreground > 0 {
			c.mu.Unlock()
			return provider.ErrUnsupported
		}
		// Reserve and publish the cancellation hook together. Foreground
		// work can preempt a background visit, never another user request.
		select {
		case guard.busy <- struct{}{}:
			guard.probe = stop
		default:
			c.mu.Unlock()
			return provider.ErrUnsupported
		}
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			guard.probe = nil
			<-guard.busy
			c.mu.Unlock()
		}()
	} else {
		guard.foreground++
		defer func() { c.mu.Lock(); guard.foreground--; c.mu.Unlock() }()
		if guard.probe != nil {
			guard.probe()
		}
		c.mu.Unlock()
		select {
		case guard.busy <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-guard.busy }()
	}
	unregister := context.AfterFunc(guard.ctx, stop)
	defer unregister()
	if guard.ctx.Err() != nil {
		return provider.ErrNotReady
	}
	path, err := filepath.Abs(filepath.Join(c.root, "profiles", id))
	if err != nil {
		return provider.ErrNotReady
	}
	if login {
		if runtime.GOOS == "windows" && len([]rune(path)) > 185 {
			return errors.New("Windows 上的 Muse 浏览器目录过长，请缩短网关数据目录路径")
		}
		if os.MkdirAll(path, 0700) != nil {
			return errors.New("无法创建独立浏览器目录")
		}
	} else if st, err := os.Lstat(path); err != nil || !st.IsDir() {
		return provider.ErrNotReady
	}
	// The anonymous thread endpoint may return a JSON 401 without any login
	// controls. Start on the public landing page and verify a new thread only
	// after the user has authenticated.
	target := c.site + "/thread/new"
	if login {
		target = c.site + "/"
	}
	err = c.browser(ctx, path, !login || c.headlessLogin, target, run)
	if idleOnly && errors.Is(ctx.Err(), context.Canceled) {
		return provider.ErrUnsupported
	}
	return err
}

func (c *Client) browser(ctx context.Context, path string, headless bool, target string, run func(context.Context) error) error {
	opts := []chromedp.ExecAllocatorOption{chromedp.UserDataDir(path), chromedp.Flag("profile-directory", "Default"), chromedp.NoFirstRun, chromedp.NoDefaultBrowserCheck, chromedp.Flag("disable-sync", true), chromedp.Flag("disable-extensions", true), chromedp.Flag("no-sandbox", false), chromedp.WindowSize(1250, 900)}
	if p := browserPath(); p != "" {
		opts = append(opts, chromedp.ExecPath(p))
	}
	proxy, err := browserProxy(c.proxyURL)
	if err != nil {
		return err
	}
	if proxy != nil {
		// No direct fallback, including the implicit Chromium loopback exception.
		opts = append(opts, chromedp.ProxyServer(proxy.Scheme+"://"+proxy.Host),
			chromedp.Flag("proxy-bypass-list", "<-loopback>"), chromedp.Flag("disable-quic", true),
			chromedp.Flag("disable-background-networking", true), chromedp.Flag("force-webrtc-ip-handling-policy", "disable_non_proxied_udp"))
	}
	if !headless && runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "" {
		opts = append(opts, chromedp.Flag("ozone-platform", "wayland"), chromedp.Flag("disable-gpu", true))
	}
	if headless {
		opts = append(opts, chromedp.Flag("headless", "new"), chromedp.Flag("disable-gpu", true))
	}
	alloc, release := chromedp.NewExecAllocator(ctx, opts...)
	defer release()
	tab, closeTab := chromedp.NewContext(alloc, chromedp.WithErrorf(func(string, ...any) {}))
	defer closeTab()
	if proxy != nil && proxy.User != nil {
		if err := browserProxyAuth(tab, proxy); err != nil {
			return errors.New("无法启动 Muse 浏览器代理认证")
		}
	}
	if err := chromedp.Run(tab, chromedp.Navigate(target)); err != nil {
		return errors.New("无法打开 Muse 独立窗口，请确认网关主机已安装 Edge 或 Chrome 并可访问 muse.ai")
	}
	defer func() {
		grace, cancel := context.WithTimeout(tab, 4*time.Second)
		defer cancel()
		_ = chromedp.Cancel(grace)
	}()
	return run(tab)
}
func literal(s string) string { b, _ := json.Marshal(s); return string(b) }
func (c *Client) ready(ctx context.Context, login bool) error {
	js := `(()=>{if(location.origin!==` + literal(c.site) + ` || !(location.pathname.startsWith('/thread/') || (` + strconv.FormatBool(login) + ` && location.pathname==='/')))return false;
 const field=document.querySelector("textarea"),shell=document.querySelector("[data-hatch-shell-hydration-state]");
 return document.readyState==="complete" && !document.body.innerText.includes("Connecting...") && !!field && field.offsetWidth>0 && !field.disabled && (!shell || shell.dataset.hatchShellHydrationState==="hydrated") &&
 !!document.querySelector('[data-testid="hatch-dock-more"],button[aria-label="Settings"],button[aria-label="设置"],button[aria-label="設定"]') &&
 !document.querySelector('input[type=password]') && !/^(log in|sign in|登录)$/im.test(document.body.innerText)})()`
	// Two consecutive complete login pages distinguish an expired profile
	// from a login button briefly rendered while the app is hydrating.
	stateJS := `(()=>{if(` + js + `)return 1;
     if(document.readyState==="complete" && (document.querySelector('input[type=password]') ||
      [...document.querySelectorAll("button,a")].some(b=>b.offsetWidth>0 && /^(log in|sign in|登录|登入|登陆)$/i.test(b.innerText.trim()))))return -1;
     return 0})()`
	signedOut := false
	for {
		var state int
		if err := chromedp.Run(ctx, chromedp.Evaluate(stateJS, &state)); err == nil {
			if state == 1 {
				return nil
			}
			if !login && state == -1 && signedOut {
				return provider.ErrNotReady
			}
			signedOut = state == -1
		} else {
			signedOut = false
		}
		select {
		case <-ctx.Done():
			if login {
				return errors.New("浏览器已关闭或登录超时")
			}
			return provider.ErrNotReady
		case <-time.After(400 * time.Millisecond):
		}
	}
}
func (c *Client) loginApp(ctx context.Context, id string, o provider.BrowserLoginOptions, a *attempt) ([]byte, error) {
	if runtime.GOOS == "linux" && !c.headlessLogin && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil, errors.New("当前网关没有桌面。请启用 Docker 的 WSLg 配置，在 Windows 桌面版打开登录，或手动添加已授权的 Muse App 桥接地址")
	}
	a.report("请在网关主机的独立浏览器中登录 Muse App，进入新对话页后会自动保存。")
	err := c.page(ctx, id, true, func(tab context.Context) error {
		if err := c.ready(tab, true); err != nil {
			return err
		}
		// Chromium batches profile writes. Keep the login page alive through
		// the first flush before checking a fresh browser session.
		a.report("已进入对话页，正在等待浏览器保存登录状态。")
		return chromedp.Run(tab, chromedp.Sleep(2*time.Second))
	})
	if err != nil {
		return nil, err
	}
	a.report("正在重新打开独立目录，确认登录可以恢复。")
	check, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	if c.page(check, id, false, func(tab context.Context) error { return c.ready(tab, false) }) != nil {
		return nil, errors.New("登录未能恢复，请重新登录并允许浏览器保留站点数据")
	}
	return json.Marshal(map[string]any{"muse_mode": app, "muse_profile": id, "models": o.Models})
}

func (c *Client) submit(tab context.Context, text string) error {
	wait, stop := context.WithTimeout(tab, 35*time.Second)
	defer stop()
	if err := c.ready(wait, false); err != nil {
		return err
	}
	var ok bool
	js := `(()=>{if(location.origin!==` + literal(c.site) + ` || !['/thread/new','/thread/new/'].includes(location.pathname) || document.querySelector('[class*="hatch-agent-bubble-bg"],[data-testid^="hatch-chat-attachment-presentation-"]'))return false;
 const t=document.querySelector("textarea");if(!t||t.value)return false;t.focus();
 Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,'value').set.call(t,` + literal(text) + `);
 t.dispatchEvent(new Event("input",{bubbles:true}));return true})()`
	if chromedp.Run(tab, chromedp.Evaluate(js, &ok)) != nil || !ok {
		return errors.New("未找到空白 Muse 会话，未发送请求")
	}
	click := `(()=>{if(location.origin!==` + literal(c.site) + ` || document.querySelector("textarea")?.value!==` + literal(text) + `)return false;
 const b=[...document.querySelectorAll('button,[role=button]')].find(el=>el.offsetWidth && !el.disabled && /send|发送|發送|submit/i.test((el.ariaLabel||'')+' '+(el.dataset.testid||'')));
 if(!b)return false;b.click();return true})()`
	if err := chromedp.Run(tab, chromedp.Poll(click, &ok, chromedp.WithPollingTimeout(4*time.Second))); err != nil || !ok {
		return errors.New("无法确认 Muse 发送按钮")
	}
	return nil
}
func (c *Client) turn(ctx context.Context, id, text, kind string) (string, error) {
	var output string
	err := c.page(ctx, id, false, func(tab context.Context) error {
		if err := c.submit(tab, text); err != nil {
			return err
		}
		js := `(()=>{if(location.origin!==` + literal(c.site) + `)return {expired:true};
 const b=[...document.querySelectorAll('div[class*="hatch-agent-bubble-bg"]')].at(-1);
 const file=[...document.querySelectorAll('[data-testid^="hatch-chat-attachment-presentation-"] '+` + literal(map[string]string{"image": "img", "video": "video"}[kind]) + `)].at(-1);
 return {text:b?.innerText?.trim()||'',media:file?.currentSrc||file?.src||'',busy:!!document.querySelector('button[aria-label*="Stop" i],button[aria-label*="停止"]'),approval:!!document.querySelector('[data-testid="hatch-inline-approval-card"]')}})()`
		var prev string
		stable := 0
		for {
			select {
			case <-tab.Done():
				return tab.Err()
			case <-time.After(400 * time.Millisecond):
			}
			var v struct {
				Text     string `json:"text"`
				Media    string `json:"media"`
				Busy     bool   `json:"busy"`
				Approval bool   `json:"approval"`
				Expired  bool   `json:"expired"`
			}
			if chromedp.Run(tab, chromedp.Evaluate(js, &v)) != nil {
				continue
			}
			if v.Expired {
				return provider.ErrNotReady
			}
			if v.Approval {
				return errors.New("Muse 要求用户确认操作，网关不会自动批准")
			}
			if kind != "chat" && v.Media != "" && !v.Busy {
				var err error
				output, err = c.attachment(tab, v.Media, kind)
				return err
			}
			if kind == "chat" && !v.Busy && v.Text != "" && v.Text == prev {
				stable++
				if stable >= 3 {
					output = v.Text
					return nil
				}
			} else {
				stable = 0
			}
			prev = v.Text
		}
	})
	return output, err
}

func (c *Client) ChatNonStream(ctx context.Context, cred provider.Credential, r *provider.ChatRequest) (*provider.ChatResult, error) {
	switch cred.Field("muse_mode") {
	case code:
		return c.direct.ChatNonStream(ctx, cred, r)
	case app:
	default:
		return c.Client.ChatNonStream(ctx, cred, r)
	}
	if r.Model != "muse-chat" || len(r.Tools) > 0 || len(r.ToolChoice) > 0 {
		return nil, provider.MediaInvalid("内置 Muse App 仅支持 muse-chat 文本对话，工具调用请用 Muse Code")
	}
	var prompt strings.Builder
	for _, m := range r.Messages {
		var text string
		if json.Unmarshal(m.Content, &text) != nil || len(m.ToolCalls) > 0 {
			return nil, provider.MediaInvalid("内置 Muse App 需要纯文本消息")
		}
		if len(r.Messages) == 1 && m.Role == "user" {
			prompt.WriteString(text)
		} else {
			fmt.Fprintf(&prompt, "%s: %s\n", m.Role, text)
		}
	}
	if prompt.Len() == 0 || prompt.Len() > 128<<10 {
		return nil, provider.MediaInvalid("Muse App 对话为空或超过 128 KiB")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	text, err := c.turn(ctx, cred.Field("muse_profile"), prompt.String(), "chat")
	if err != nil {
		return nil, &provider.Failure{Status: 502, Message: "Muse App 对话未完成，请检查登录和网页状态", NoRetry: true}
	}
	content, _ := json.Marshal(text)
	return &provider.ChatResult{ID: "chatcmpl-" + newID(), Created: time.Now().Unix(), Model: r.Model, FinishReason: "stop", Message: provider.Message{Role: "assistant", Content: content}}, nil
}
func (c *Client) ChatStream(ctx context.Context, cred provider.Credential, r *provider.ChatRequest) (*provider.Stream, error) {
	switch cred.Field("muse_mode") {
	case code:
		return c.direct.ChatStream(ctx, cred, r)
	case app:
	default:
		return c.Client.ChatStream(ctx, cred, r)
	}
	result, err := c.ChatNonStream(ctx, cred, r)
	if err != nil {
		return nil, err
	}
	chunk, _ := json.Marshal(map[string]any{"id": result.ID, "created": result.Created, "object": "chat.completion.chunk", "model": r.Model, "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": result.Message.Content}, "finish_reason": "stop"}}})
	buf := bytes.NewBufferString("data: ")
	buf.Write(chunk)
	buf.WriteString("\n\ndata: [DONE]\n\n")
	return &provider.Stream{Body: io.NopCloser(buf), ContentType: "text/event-stream", Model: r.Model}, nil
}
