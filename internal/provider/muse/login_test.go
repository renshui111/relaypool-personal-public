package muse

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "login" {
		path := os.Getenv("MUSE_AUTH_PATH")
		if os.Getenv("META_API_KEY") != "" || filepath.Dir(path) != os.Getenv("HOME") || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "relaypool-muse-login-") {
			os.Exit(3)
		}
		if os.WriteFile(path, []byte(`{"providers":{"meta":{"api_key":"test-model-key","access_token":"not-for-model-api"}}}`), 0600) != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func testClient(t *testing.T, name string) *Client {
	t.Helper()
	cfg := compatible.Config{Timeout: 10 * time.Second}
	c := New(compatible.NewFor(name, "", cfg), t.TempDir(), cfg)
	t.Cleanup(c.Close)
	return c
}
func authorize(t *testing.T, c *Client) provider.Credential {
	t.Helper()
	s, err := c.BeginBrowserLogin(t.Context(), provider.BrowserLoginOptions{Region: "global"})
	if err != nil {
		t.Fatal(err)
	}
	saved := false
	defer func() { c.EndLogin(s, saved) }()
	deadline := time.Now().Add(40 * time.Second)
	for {
		raw, ok, err := c.PollBrowserLogin(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			cred, err := c.DecodeCredential(raw)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "not-for-model-api") {
				t.Fatal("unexpected credential")
			}
			saved = true
			return cred
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout", s.Progress)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Opt in separately. This fetches the pinned official program in an empty
// temporary directory and never initiates authentication.
func TestOfficialCodeInstaller(t *testing.T) {
	if os.Getenv("RELAYPOOL_TEST_MUSE_DOWNLOAD") != "1" {
		t.Skip("requires a large network download")
	}
	t.Setenv("RELAYPOOL_MUSE_CLI", "")
	c := testClient(t, code)
	exe, err := c.binary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.binary(t.Context())
	if err != nil || again != exe {
		t.Fatal("installer cache", err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "login", "--help")
	cmd.Dir = c.root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "HOME=" + c.root, "USERPROFILE=" + c.root, "LOCALAPPDATA=" + c.root, "APPDATA=" + c.root, "MUSE_AUTH_PATH=" + filepath.Join(c.root, "auth.json")}
	help, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(strings.ToLower(string(help)), "login") {
		t.Fatal("login command unavailable", err)
	}
}

func TestCodeLogin(t *testing.T) {
	c := testClient(t, code)
	exe, _ := os.Executable()
	t.Setenv("RELAYPOOL_MUSE_CLI", exe)
	t.Setenv("META_API_KEY", "do-not-use")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-model-key" {
			t.Error("wrong credential")
		}
		switch r.URL.Path {
		case "/muse-code/models":
			http.NotFound(w, r)
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"muse-spark-test"},{"id":"muse-image-1.0"},{"id":"muse-video"}]}`)
		case "/v1/responses":
			io.WriteString(w, `{"id":"resp_1","object":"response","model":"muse-spark-test","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}`)
		case "/v1/chat/completions":
			var body struct{ Stream bool }
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid chat body")
			}
			if body.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"OK"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
				return
			}
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer up.Close()
	c.metaBase = up.URL + "/v1"
	c.direct = compatible.NewFor("muse", c.metaBase, compatible.Config{Timeout: 10 * time.Second})
	cred := authorize(t, c)
	if cred.Field("models") != `["muse-spark-test"]` {
		t.Fatal("catalog missing")
	}
	reply, err := c.ChatNonStream(t.Context(), cred, &provider.ChatRequest{Model: "muse-spark-test", Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"test"`)}}})
	if err != nil || reply.Message.ContentText() != "OK" {
		t.Fatal(err)
	}
	req := &provider.ChatRequest{Model: "muse-spark-test", Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"test"`)}}}
	stream, err := c.ChatStream(t.Context(), cred, req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	b, err := io.ReadAll(stream.Body)
	if err != nil || !strings.Contains(string(b), "OK") || !strings.Contains(string(b), "[DONE]") {
		t.Fatal("SSE", err)
	}
	req.NativeInput = json.RawMessage(`"test"`)
	reply, err = c.ChatNonStream(t.Context(), cred, req)
	if err != nil || reply.Message.ContentText() != "OK" {
		t.Fatal("responses", err)
	}
}
func TestCodeCancel(t *testing.T) {
	c := testClient(t, code)
	t.Setenv("RELAYPOOL_MUSE_CLI", filepath.Join(t.TempDir(), "absent"))
	s, err := c.BeginBrowserLogin(t.Context(), provider.BrowserLoginOptions{Region: "global"})
	if err != nil {
		t.Fatal(err)
	}
	c.EndLogin(s, false)
	if raw, ok, err := c.PollBrowserLogin(t.Context(), s); err == nil || ok || len(raw) != 0 {
		t.Fatal("cancelled session still active")
	}
}
func TestAppBrowserLoginAndRestore(t *testing.T) { testAppBrowser(t, false) }
func TestAppBrowserFixedProxy(t *testing.T)      { testAppBrowser(t, true) }
func testAppBrowser(t *testing.T, proxied bool) {
	if os.Getenv("RELAYPOOL_TEST_MUSE_BROWSER") != "1" {
		t.Skip("requires local Chromium")
	}
	c := testClient(t, app)
	c.headlessLogin = os.Getenv("RELAYPOOL_TEST_MUSE_WINDOW") != "1"
	var first, expired atomic.Bool
	var visits atomic.Int32
	var authenticated, challenge, direct atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxied {
			// Chromium background CONNECTs are proxy requests, not origin hits.
			if r.Method == http.MethodConnect {
				w.WriteHeader(502)
				return
			}
			if !r.URL.IsAbs() {
				t.Error("expected absolute proxy URL")
				w.WriteHeader(500)
				return
			}
			if r.URL.Path != "/thread/new" && r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			if r.Header.Get("Proxy-Authorization") != "Basic dXNlcjpwYXNz" {
				challenge.Add(1)
				w.Header().Set("Proxy-Authenticate", `Basic realm="test"`)
				w.WriteHeader(407)
				return
			}
			authenticated.Add(1)
		}
		if r.URL.Path != "/thread/new" && r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if _, err := r.Cookie("synthetic"); err != nil {
			if r.URL.Path != "/" || !first.CompareAndSwap(false, true) {
				t.Error("session not restored")
				http.Error(w, "login required", 401)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "synthetic", Value: "1", Path: "/", HttpOnly: true, MaxAge: 3600})
			io.WriteString(w, "<html><head><title>Relaypool Muse test</title></head><body><p>Relaypool Muse test - no sign-in needed</p><textarea></textarea><button>Sign in</button><script>setTimeout(()=>location.replace('/thread/new'),300)</script></body></html>")
			return
		}

		w.Header().Set("Content-Type", "text/html")
		if r.Method != "GET" {
			t.Error("browser probe submitted data")
		}
		visits.Add(1)
		if expired.Load() {
			io.WriteString(w, "<html><body><button>Sign in</button></body></html>")
			return
		}
		io.WriteString(w, `<html><head><title>Relaypool Muse test</title></head><body><p>Relaypool Muse test - no sign-in needed</p>
 <script>
 document.write('<textarea></textarea><button aria-label="Send" onclick="reply()">Send</button><button aria-label="Settings" onclick="settings()">Settings</button>')
 function settings(){document.body.insertAdjacentHTML('beforeend','<div role="dialog">Usage<br>25% used</div>')}
 function reply(){
 const t=document.querySelector('textarea').value;
 if(t.startsWith("Generate one image")){
 document.body.insertAdjacentHTML("beforeend",'<div data-testid="hatch-chat-attachment-presentation-1"><img src="data:image/png;base64,YWJj"></div>');return;
 }
 if(t.startsWith("Generate a video")){
 document.body.insertAdjacentHTML("beforeend",'<div data-testid="hatch-chat-attachment-presentation-2"><video src="data:video/mp4;base64,AAAAGGZ0eXBtcDQy"></video></div>');return;
 }
 const b=document.createElement('div');b.className='hatch-agent-bubble-bg';b.innerText=t+' OK';document.body.append(b)
 }
 </script></body></html>`)
	}))
	defer up.Close()
	c.site = up.URL
	var origin *httptest.Server
	if proxied {
		origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1); w.WriteHeader(500) }))
		defer origin.Close()
		c.site = origin.URL
		c.proxyURL = strings.Replace(up.URL, "://", "://user:pass@", 1)
	}
	cred := authorize(t, c)
	ctx, stop := context.WithTimeout(t.Context(), 75*time.Second)
	defer stop()
	count := visits.Load()
	before := authenticated.Load()
	if err := c.KeepSessionAlive(ctx, cred); err != nil {
		t.Fatal("session check", err)
	}
	if visits.Load() != count+1 {
		t.Fatal("probe opened unexpected pages")
	}
	if proxied && authenticated.Load() <= before {
		t.Fatal("probe missed fixed proxy")
	}
	req := &provider.ChatRequest{Model: "muse-chat", Messages: []provider.Message{{Role: "user", Content: json.RawMessage(`"hello"`)}}}
	reply, err := c.ChatNonStream(ctx, cred, req)
	if err != nil || reply.Message.ContentText() != "hello OK" {
		t.Fatal("chat", err)
	}
	stream, err := c.ChatStream(ctx, cred, req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(stream.Body)
	stream.Close()
	if !strings.Contains(string(b), "hello OK") || !strings.Contains(string(b), "[DONE]") {
		t.Fatal("stream")
	}
	q, err := c.FetchQuota(ctx, cred)
	if err != nil || len(q.Amounts) != 1 || *q.Amounts[0].Remaining != 75 {
		t.Fatal(q, err)
	}
	media := provider.MediaRequest{Kind: "image", Model: "muse-image", Params: map[string]json.RawMessage{"prompt": json.RawMessage(`"sample"`)}}
	im, err := c.GenerateMedia(ctx, cred, media)
	if err != nil || im.Data[0].Base64 != "YWJj" {
		t.Fatal("image", err)
	}
	media.Kind, media.Model = "video", "muse-video"
	v, err := c.GenerateMedia(ctx, cred, media)
	if err != nil {
		t.Fatal(err)
	}
	media.JobID = v.RequestID
	media.Download = true
	for {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		status, err := c.GenerateMedia(ctx, cred, media)
		if err != nil || status.Status == "failed" {
			t.Fatal("video", err)
		}
		if status.Content != nil {
			data, _ := io.ReadAll(status.Content)
			status.Content.Close()
			if !strings.Contains(string(data), "ftyp") {
				t.Fatal("invalid fixture")
			}
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	expired.Store(true)
	probe, stopProbe := context.WithTimeout(ctx, 8*time.Second)
	defer stopProbe()
	if err := c.KeepSessionAlive(probe, cred); err != provider.ErrNotReady || probe.Err() != nil {
		t.Fatal("login screen not detected before timeout", err)
	}
	if proxied {
		if authenticated.Load() < 7 || challenge.Load() == 0 || direct.Load() != 0 {
			t.Fatalf("auth=%d challenge=%d direct=%d", authenticated.Load(), challenge.Load(), direct.Load())
		}
		up.Close()
		before := direct.Load()
		if err := c.page(ctx, cred.Field("muse_profile"), false, func(context.Context) error { return nil }); err == nil || direct.Load() != before {
			t.Fatal("proxy outage bypassed")
		}
	}
	c.Forget(cred.Field("muse_profile"))
	if _, err := os.Stat(filepath.Join(c.root, "profiles", cred.Field("muse_profile"))); !os.IsNotExist(err) {
		t.Fatal("profile retained")
	}
}
