package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
	"github.com/relaypool/relaypool/internal/provider/muse"
	"github.com/relaypool/relaypool/internal/store"
)

type egressRoute struct {
	lastIP    string
	checkedAt time.Time
	proxy     *url.URL
	adapter   provider.Provider
}
type egressRoutes struct {
	mu     sync.RWMutex
	routes map[string]*egressRoute
	failed bool // immutable after startup
}

func supportsEgress(family string) bool {
	return family != ""
}

func (routes *egressRoutes) set(id string, route *egressRoute) {
	routes.mu.Lock()
	defer routes.mu.Unlock()
	if route == nil {
		delete(routes.routes, id)
		return
	}
	if routes.routes == nil {
		routes.routes = make(map[string]*egressRoute)
	}
	routes.routes[id] = route
}

func (routes *egressRoutes) get(id string) *egressRoute {
	routes.mu.RLock()
	defer routes.mu.RUnlock()
	if routes.failed {
		return &egressRoute{}
	}
	return routes.routes[id]
}

func (routes *egressRoutes) view(account store.Account) map[string]any {
	route := routes.get(account.ID)
	v := map[string]any{"supported": supportsEgress(account.Provider), "enabled": route != nil}
	if route != nil {
		if route.proxy == nil || route.adapter == nil {
			v["blocked"] = true
		} else {
			v["endpoint"] = route.proxy.Scheme + "://" + route.proxy.Host
		}
	}
	return v
}

func (s *Server) initEgress() {
	s.registry.SetAccountLookup(func(id string) (provider.Provider, bool) {
		route := s.egress.get(id)
		if route == nil {
			return nil, false
		}
		return route.adapter, true
	})
	if s.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entries, err := s.store.ListAccountEgress(ctx)
	if err != nil {
		s.egress.failed = true
		log.Print("无法加载账号出口，已阻止账号出站请求，请检查数据库并重启")
		return
	}
	for _, entry := range entries {
		route := s.newEgressRoute(entry.Provider, entry.ProxyURL)
		if route == nil {
			route = &egressRoute{}
			log.Print("账号出口配置失效，已阻止对应账号的出站请求")
		}
		s.egress.set(entry.ID, route)
	}
}

func (s *Server) newEgressRoute(family, raw string) *egressRoute {
	if !supportsEgress(family) || len(raw) > 2048 || strings.ContainsAny(raw, "?#\r\n\t ") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(u.Hostname(), "%@;,=") {
		return nil
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil
	}
	if u.User != nil {
		password, _ := u.User.Password()
		if u.User.Username() == "" || strings.ContainsAny(password+u.User.Username(), "\r\n\x00") {
			return nil
		}
		if strings.HasPrefix(u.Scheme, "socks") && (len(password) > 255 || len(u.User.Username()) > 255) {
			return nil
		}
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	listenHost, listenPort, _ := net.SplitHostPort(s.cfg.Listen)
	if host == "" || (strconv.Itoa(port) == listenPort && (host == listenHost || host == "localhost" || host == "host.docker.internal" || net.ParseIP(host).IsLoopback() || net.ParseIP(host).IsUnspecified())) {
		return nil
	}
	cfg := s.cfg
	cfg.Upstream.ProxyURL = u.String()
	if family == "muse-app" || family == "muse-code" {
		original, _ := s.registry.Lookup(family)
		c, ok := original.(*muse.Client)
		if !ok {
			return nil
		}
		if family == "muse-app" && strings.HasPrefix(u.Scheme, "socks") && u.User != nil {
			return nil
		}
		opts := compatible.Config{Timeout: cfg.Upstream.Timeout, HeaderTimeout: cfg.Upstream.HeaderTimeout, IdleTimeout: cfg.Upstream.IdleTimeout, ProxyURL: cfg.Upstream.ProxyURL}
		for _, profile := range compatible.Profiles() {
			if profile.ID == family {
				return &egressRoute{proxy: u, adapter: c.Routed(compatible.NewFor(family, profile.DefaultBaseURL, opts), opts)}
			}
		}
		return nil
	}
	adapter, err := buildProviders(cfg, family).Lookup(family)
	if err != nil {
		return nil
	}
	return &egressRoute{proxy: u, adapter: adapter}
}

func (s *Server) egressAccount(w http.ResponseWriter, r *http.Request) (store.Account, bool) {
	id := r.PathValue("id")
	if !keyFromRequest(r).Permissions.AllAccounts {
		writeError(w, 403, "key_permission_denied", "仅具有全部账号权限的管理员可管理出口")
		return store.Account{}, false
	}
	if s.egress.failed {
		writeError(w, 503, "egress_unavailable", "账号出口配置加载失败，请检查数据库并重启")
		return store.Account{}, false
	}
	account, err := s.store.GetAccount(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "not_found", "账号不存在")
		return store.Account{}, false
	}
	if err != nil {
		writeError(w, 500, "internal_error", "读取账号失败")
		return store.Account{}, false
	}
	if !s.registry.Has(account.Provider) {
		writeError(w, 400, "unsupported_provider", "账号渠道未注册")
		return store.Account{}, false
	}
	return account, true
}

func writeProxyProblem(w http.ResponseWriter, family string) {
	msg := "请填写有效的 HTTP、HTTPS 或 SOCKS5 代理地址和端口"
	if family == "muse-app" {
		msg = "Muse App 支持 HTTP(S) 或免密 SOCKS5，请检查协议、地址和端口"
	}
	writeError(w, 400, "invalid_proxy", msg)
}

func (s *Server) prepareEgress(w http.ResponseWriter, r *http.Request, family, raw string) (*egressRoute, bool) {
	if raw == "" {
		return nil, true
	}
	if !keyFromRequest(r).Permissions.AllAccounts {
		writeError(w, 403, "key_permission_denied", "仅具有全部账号权限的管理员可管理出口")
		return nil, false
	}
	if !s.store.CredentialsEncrypted() || s.egress.failed {
		writeError(w, 503, "egress_unavailable", "账号出口存储不可用")
		return nil, false
	}
	route := s.newEgressRoute(family, raw)
	if route == nil {
		writeProxyProblem(w, family)
		return nil, false
	}
	return route, true
}

// Only for a newly created row, before attaching a credential or exposing
// a pending session for polling. A failed bind must not leave an active account.
func (s *Server) saveInitialEgress(w http.ResponseWriter, r *http.Request, id string, route *egressRoute) bool {
	if route == nil {
		return true
	}
	if err := s.store.SetAccountEgress(r.Context(), id, route.proxy.String()); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.store.DeleteAccount(ctx, id); err != nil {
			log.Print("账号出口保存失败，无法清理未完成的账号")
		}
		writeError(w, 500, "internal_error", "无法保存账号出口，已取消创建")
		return false
	}
	s.egress.set(id, route)
	return true
}

func (s *Server) handleAccountEgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProxyURL string `json:"proxy_url"`
		Inherit  bool   `json:"inherit"`
	}
	if decodeJSONBody(w, r, &req, 8192) != nil || req.Inherit == (req.ProxyURL != "") {
		writeError(w, 400, "invalid_request", "请填写代理地址或明确选择恢复全局设置")
		return
	}
	if !s.loginStartMu.TryLock() {
		writeError(w, 409, "account_busy", "正在启动授权，请稍后重试")
		return
	}
	defer s.loginStartMu.Unlock()
	s.accountMu.Lock()
	defer s.accountMu.Unlock()
	account, ok := s.egressAccount(w, r)
	if !ok {
		return
	}
	id := account.ID
	s.loginMu.Lock()
	pending := false
	for _, login := range s.logins {
		if login.account.ID == id {
			pending = true
			break
		}
	}
	s.loginMu.Unlock()
	if item, _ := s.pool.ByID(id); pending || item.InFlight > 0 {
		writeError(w, 409, "account_busy", "请等账号授权和调用完成后再修改出口")
		return
	}
	if account.Provider == "muse-app" && account.AuthType == "oauth" && account.HasCredential {
		original, _ := s.registry.Lookup("muse-app")
		if app, ok := original.(*muse.Client); ok {
			record, err := s.store.GetCredential(r.Context(), id)
			if err != nil {
				writeError(w, 500, "internal_error", "读取 Muse 登录状态失败")
				return
			}
			cred, err := app.DecodeCredential(record.Payload)
			if err == nil && app.ProfileBusy(cred.Field("muse_profile")) {
				writeError(w, 409, "account_busy", "请等 Muse 浏览器或视频任务结束后再修改出口")
				return
			}
		}
	}
	var route *egressRoute
	if !req.Inherit {
		route = s.newEgressRoute(account.Provider, req.ProxyURL)
		if route == nil {
			writeProxyProblem(w, account.Provider)
			return
		}
		if !s.store.CredentialsEncrypted() {
			writeError(w, 503, "encryption_required", "请先启用凭证加密")
			return
		}
	}
	if err := s.store.SetAccountEgress(r.Context(), id, req.ProxyURL); err != nil {
		writeError(w, 500, "internal_error", "保存出口失败，原设置保留")
		return
	}
	s.egress.set(id, route)
	s.invalidateQuotaCache(id)
	writeJSON(w, 200, s.egress.view(account))
}

// Keep manual IP observations in memory, discard them on rebind or restart.
// Compare only recent successful probes, without disclosing other account IDs.
func (routes *egressRoutes) recordIP(id string, route *egressRoute, ip string, now time.Time) (int, bool) {
	routes.mu.Lock()
	defer routes.mu.Unlock()
	if routes.routes[id] != route {
		return 0, false
	}
	route.lastIP, route.checkedAt = ip, now
	count := 0
	for otherID, other := range routes.routes {
		if id != otherID && other.lastIP == ip && now.Sub(other.checkedAt) < 15*time.Minute {
			count++
		}
	}
	return count, true
}

func (s *Server) handleTestEgress(w http.ResponseWriter, r *http.Request) {
	account, ok := s.egressAccount(w, r)
	if !ok {
		return
	}
	route := s.egress.get(account.ID)
	if route == nil || route.proxy == nil {
		writeError(w, 409, "proxy_required", "请先保存有效代理")
		return
	}
	// A built-in App account actually uses Chromium, not Go's HTTP client.
	var ip string
	var err error
	if app, ok := route.adapter.(*muse.Client); ok && account.Provider == "muse-app" && account.AuthType == "oauth" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		var body []byte
		body, err = app.ProbeIP(ctx)
		if err == nil {
			ip, err = parseProbeIP(body)
		}
	} else {
		ip, err = probeEgress(r.Context(), route.proxy)
	}
	if s.egress.get(account.ID) != route {
		writeError(w, 409, "proxy_changed", "出口已变化，请重新检测")
		return
	}
	if err != nil {
		writeError(w, 502, "proxy_probe_failed", "无法通过指定代理获取出口 IP，请检查代理或检测服务。未尝试直连")
		return
	}
	shared, ok := s.egress.recordIP(account.ID, route, ip, time.Now())
	if !ok {
		writeError(w, 409, "proxy_changed", "出口已变化，请重新检测")
		return
	}
	writeJSON(w, 200, map[string]any{"ip": ip, "other_accounts": shared})
}

// Isolated from the account's upstream client. Never forward API keys,
// cookies, redirects or user-specified target URLs to the IP service.
func probeEgress(ctx context.Context, proxy *url.URL) (string, error) {
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, MaxResponseHeaderBytes: 16384}
	client := &http.Client{Timeout: 8 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org?format=json", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if resp.StatusCode != 200 || err != nil {
		return "", errors.New("invalid IP response")
	}
	return parseProbeIP(body)
}

func parseProbeIP(body []byte) (string, error) {
	var result struct {
		IP string `json:"ip"`
	}
	if len(body) > 1024 || json.Unmarshal(body, &result) != nil {
		return "", errors.New("invalid IP response")
	}
	ip, err := netip.ParseAddr(result.IP)
	if err != nil || ip.Zone() != "" {
		return "", errors.New("invalid IP address")
	}
	return ip.Unmap().String(), nil
}
