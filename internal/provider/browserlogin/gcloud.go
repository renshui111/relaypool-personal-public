package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// A fresh ADC login is run with an empty home. Do not inspect the user's
// gcloud configuration, cached sessions, or GOOGLE_APPLICATION_CREDENTIALS.
var cloudSlots = make(chan struct{}, 3)
var errSDK = errors.New("Google Cloud CLI 授权未完成，请重新开始并使用本次 Google 页面显示的一次性验证码")

type cloudOutput struct {
	buf   string
	link  chan string
	found bool
}

func (w *cloudOutput) Write(p []byte) (int, error) {
	if w.found {
		return len(p), nil
	}
	if len(w.buf)+len(p) > 64<<10 {
		return 0, errSDK
	}
	w.buf += string(p)
	for strings.Contains(w.buf, "\n") {
		var line string
		line, w.buf, _ = strings.Cut(w.buf, "\n")
		u, err := url.Parse(strings.TrimSpace(line))
		if err != nil || u.Scheme != "https" || u.Host != "accounts.google.com" || u.User != nil || u.Fragment != "" {
			continue
		}
		q := u.Query()
		if q.Get("redirect_uri") != "https://sdk.cloud.google.com/applicationdefaultauthcode.html" || q.Get("response_type") != "code" || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			continue
		}
		w.found = true
		w.link <- u.String()
		break
	}
	return len(p), nil
}

func startCloudLogin(parent context.Context, client *http.Client, s *provider.BrowserLoginSession) error {
	bin := strings.TrimSpace(os.Getenv("RELAYPOOL_GCLOUD"))
	if bin == "" {
		bin = "/google-cloud-sdk/bin/gcloud"
	}
	if !filepath.IsAbs(bin) {
		return errors.New("RELAYPOOL_GCLOUD 需要指向 Google Cloud CLI 的绝对路径")
	}
	if _, err := os.Stat(bin); err != nil {
		return errors.New("当前网关未安装 Google Cloud CLI，请使用带 Google 登录的镜像或在高级设置中填写获准的 OAuth 客户端")
	}
	select {
	case cloudSlots <- struct{}{}:
	default:
		return errors.New("已有 3 个 Google 授权在进行，请先完成或取消")
	}
	ctx, cancel := context.WithDeadline(context.Background(), s.ExpiresAt)
	dir, err := os.MkdirTemp("", "relaypool-google-")
	if err != nil {
		cancel()
		<-cloudSlots
		return errSDK
	}
	cleanup := func() {
		cancel()
		if err := os.RemoveAll(dir); err != nil {
			log.Print("google: temporary authorization directory cleanup failed")
		}
		<-cloudSlots
	}
	args := []string{"auth", "application-default", "login", "--no-launch-browser", "--disable-quota-project", "--scopes=openid,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/cloud-platform"}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "APPDATA=" + dir, "CLOUDSDK_CONFIG=" + dir, "CLOUDSDK_CORE_DISABLE_USAGE_REPORTING=true", "CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK=true", "CLOUDSDK_CORE_DISABLE_FILE_LOGGING=true", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir}
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "SSL_CERT_FILE", "LANG"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if tr, ok := client.Transport.(*http.Transport); ok && tr.Proxy != nil {
		req, _ := http.NewRequest("GET", "https://oauth2.googleapis.com/token", nil)
		proxy, e := tr.Proxy(req)
		if e != nil || (proxy != nil && proxy.Scheme != "http" && proxy.Scheme != "https") {
			cleanup()
			return errors.New("Google Cloud CLI 登录需要 HTTP(S) 代理，其他代理请使用高级设置中的 OAuth 客户端")
		}
		if proxy != nil {
			cmd.Env = append(cmd.Env, "HTTPS_PROXY="+proxy.String(), "HTTP_PROXY="+proxy.String(), "https_proxy="+proxy.String(), "http_proxy="+proxy.String())
		}
	}
	out := &cloudOutput{link: make(chan string, 1)}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		cleanup()
		return errSDK
	}
	if cmd.Start() != nil {
		in.Close()
		cleanup()
		return errSDK
	}
	done := make(chan struct{})
	var adc provider.GoogleADC
	go func() {
		defer close(done)
		defer cleanup()
		if cmd.Wait() != nil || ctx.Err() != nil {
			return
		}
		f, e := os.Open(filepath.Join(dir, "application_default_credentials.json"))
		if e != nil {
			return
		}
		defer f.Close()
		var v struct {
			Type         string
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
			RefreshToken string `json:"refresh_token"`
		}
		if json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&v) != nil || v.Type != "authorized_user" || v.ClientID == "" || v.RefreshToken == "" || v.ClientSecret == "" {
			return
		}
		adc = provider.GoogleADC{ClientID: v.ClientID, ClientSecret: v.ClientSecret, RefreshToken: v.RefreshToken}
	}()
	end := func() { cancel(); in.Close(); <-done }
	timer := time.NewTimer(18 * time.Second)
	defer timer.Stop()
	select {
	case s.AuthURL = <-out.link:
	case <-timer.C:
		end()
		return errSDK
	case <-parent.Done():
		end()
		return parent.Err()
	case <-done:
		return errSDK
	}
	s.Mode = "google_code"
	s.Options.RedirectURI = ""
	s.EndGrant = end
	var once sync.Once
	s.GoogleADC = func(code string) (provider.GoogleADC, error) {
		if code == "" || len(code) > 4096 || strings.ContainsAny(code, " \t\r\n\x00") || strings.Contains(code, "://") {
			return provider.GoogleADC{}, errors.New("请仅粘贴 Google 页面显示的一次性验证码")
		}
		once.Do(func() { _, _ = io.WriteString(in, code+"\n"); in.Close() })
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			end()
			return provider.GoogleADC{}, errSDK
		}
		if adc.RefreshToken == "" {
			return provider.GoogleADC{}, errSDK
		}
		return adc, nil
	}
	return nil
}
