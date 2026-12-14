package muse

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// Official Muse Code 1.4.28-R10562.1 release manifest. Never execute a
// downloaded program without matching both the pinned size and SHA-256.
//
//go:embed cli.json
var releases []byte

type artifact struct {
	URL, Checksum string
	Size          int64
}

func verified(path string, a artifact) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, a.Size+1))
	return err == nil && n == a.Size && hex.EncodeToString(hash.Sum(nil)) == a.Checksum
}
func (c *Client) binary(ctx context.Context) (string, error) {
	if exe := os.Getenv("RELAYPOOL_MUSE_CLI"); exe != "" {
		if !filepath.IsAbs(exe) {
			return "", errors.New("RELAYPOOL_MUSE_CLI 需要可执行文件的绝对路径")
		}
		return exe, nil
	}
	if !c.install.TryLock() {
		return "", errors.New("正在准备 Muse Code 登录程序，请稍后重试")
	}
	defer c.install.Unlock()
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	name := map[string]string{"amd64": "x86", "arm64": "aarch64"}[runtime.GOARCH] + "_" + platform
	var list map[string]artifact
	if json.Unmarshal(releases, &list) != nil || list[name].Size < 1 {
		return "", errors.New("当前平台需设置 RELAYPOOL_MUSE_CLI")
	}
	a := list[name]
	dir, err := filepath.Abs(filepath.Join(c.root, "bin"))
	if err != nil || os.MkdirAll(dir, 0700) != nil {
		return "", errors.New("无法创建 Muse Code 运行目录")
	}
	exe := filepath.Join(dir, "muse-"+a.Checksum[:16])
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if verified(exe, a) {
		return exe, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return "", err
	}
	failure := errors.New("Muse 官方登录程序下载或校验失败，请检查网络、磁盘空间或配置 RELAYPOOL_MUSE_CLI")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", failure
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", failure
	}
	file, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return "", failure
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, io.LimitReader(res.Body, a.Size+1))
	if file.Close() != nil || err != nil || !verified(file.Name(), a) || os.Chmod(file.Name(), 0700) != nil || os.Rename(file.Name(), exe) != nil {
		return "", failure
	}
	return exe, nil
}

type loginOutput struct {
	a    *attempt
	tail string
}

var verifyLink = regexp.MustCompile(`https://(?:auth\.meta\.com|www\.meta\.com|meta\.com)/[a-zA-Z0-9_?&=./%+~-]+`)

func (w *loginOutput) Write(p []byte) (int, error) {
	w.tail += string(p)
	if len(w.tail) > 4096 {
		w.tail = w.tail[len(w.tail)-4096:]
	}
	if link := verifyLink.FindString(w.tail); link != "" {
		w.a.mu.Lock()
		w.a.link = link
		w.a.mu.Unlock()
	}
	return len(p), nil
}

func (c *Client) codeCatalog(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, error) {
	models, err := c.direct.FetchMuseCodeCatalog(ctx, cred)
	if err != nil {
		return nil, err
	}
	var selected []string
	if cred.Field("muse_auto_models") != "true" {
		_ = json.Unmarshal([]byte(cred.Field("models")), &selected)
	}
	chat := models[:0]
	for _, m := range models {
		if (len(selected) == 0 || slices.Contains(selected, m.NativeModel)) && !strings.HasPrefix(m.NativeModel, "muse-image") && !strings.HasPrefix(m.NativeModel, "muse-video") {
			chat = append(chat, m)
		}
	}
	return chat, nil
}

func (c *Client) loginCode(ctx context.Context, o provider.BrowserLoginOptions, a *attempt) ([]byte, error) {
	// A bound route must not depend on whether a particular CLI honors proxy
	// environment variables. The device flow also works in headless containers.
	if c.proxyURL != "" || os.Getenv("RELAYPOOL_MUSE_DEVICE_LOGIN") == "1" || (runtime.GOOS == "linux" && os.Getenv("RELAYPOOL_MUSE_CLI") == "" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "") {
		key, err := c.deviceLogin(ctx, a)
		if err != nil {
			return nil, err
		}
		return c.verifyCodeKey(ctx, o, a, key)
	}
	a.report("正在准备并校验官方 Muse Code 登录程序，首次运行可能需要几分钟。")
	exe, err := c.binary(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "relaypool-muse-login-")
	if err != nil {
		return nil, errors.New("无法创建专用授权目录")
	}
	defer os.RemoveAll(dir)
	// The CLI is given a new, empty home for this attempt. Never fall back
	// to a developer's existing session or inherited API key.
	path := filepath.Join(dir, "auth.json")
	cmd := exec.CommandContext(ctx, exe, "login")
	cmd.Dir = dir
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "TEMP", "TMP", "LANG", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "SSL_CERT_FILE"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+dir, "USERPROFILE="+dir, "APPDATA="+dir, "LOCALAPPDATA="+dir, "XDG_CONFIG_HOME="+dir, "MUSE_AUTH_PATH="+path)
	output := &loginOutput{a: a}
	cmd.Stdout = output
	cmd.Stderr = output
	cmd.WaitDelay = 2 * time.Second
	a.report("请在官方 Muse Code 打开的浏览器中确认登录。")
	if err = cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil, errors.New("官方 muse login 未完成，请确认客户端版本和网络后重试")
	}
	var doc struct {
		Providers map[string]struct {
			Key string `json:"api_key"`
		}
	}
	f, err := os.Open(path)
	// Some versions only honor XDG_CONFIG_HOME or HOME. Both are unique
	// to this login, so these paths cannot point to an existing session.
	for _, alternative := range []string{filepath.Join(dir, "muse", "auth.json"), filepath.Join(dir, ".config", "muse", "auth.json")} {
		if !os.IsNotExist(err) {
			break
		}
		f, err = os.Open(alternative)
	}
	if err != nil {
		return nil, errors.New("本次登录没有写入专用授权文件")
	}
	defer f.Close()
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&doc) != nil {
		return nil, errors.New("无法解析本次 Muse 授权结果")
	}
	key := strings.TrimSpace(doc.Providers["meta"].Key)
	if key == "" {
		return nil, errors.New("登录完成，但账号未获得模型调用密钥")
	}
	return c.verifyCodeKey(ctx, o, a, key)
}
func (c *Client) verifyCodeKey(ctx context.Context, o provider.BrowserLoginOptions, a *attempt, key string) ([]byte, error) {
	a.report("正在用本次授权查询 Meta 型号。")
	verify, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	probe := provider.Credential{Fields: map[string]string{"base_url": c.metaBase, "api_key": key}}
	models, err := c.codeCatalog(verify, probe)
	if err != nil || len(models) == 0 {
		return nil, errors.New("授权后无法查询 Meta 型号，未保存账号")
	}
	names := make([]string, 0, len(models))
	available := make(map[string]bool)
	for _, m := range models {
		available[m.NativeModel] = true
		if len(o.Models) == 0 {
			names = append(names, m.NativeModel)
		}
	}
	for _, name := range o.Models {
		if !available[name] {
			return nil, errors.New("填写的型号未出现在 Muse Code 账号目录中，请留空后重试")
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("没有可用的 Muse Code 聊天型号")
	}
	payload := map[string]any{"muse_mode": code, "api_key": key, "base_url": c.metaBase, "models": names, "muse_auto_models": len(o.Models) == 0}
	if a.usage != nil {
		payload["muse_usage"] = a.usage
	}
	return json.Marshal(payload)
}
