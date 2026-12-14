package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider/muse"
)

// Optional smoke test. The local proxy accepts only the fixed IP service,
// forwards encrypted bytes without reading TLS, and never sees any account data.
func TestMusePublicEgress(t *testing.T) {
	if os.Getenv("RELAYPOOL_TEST_MUSE_IP") != "1" {
		t.Skip("requires local Chromium and ipify access")
	}
	var tunnels atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "api.ipify.org:443" {
			w.WriteHeader(403)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("gateway credentials on CONNECT")
			w.WriteHeader(403)
			return
		}
		remote, err := net.DialTimeout("tcp", "api.ipify.org:443", 5*time.Second)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer remote.Close()
		local, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer local.Close()
		deadline := time.Now().Add(20 * time.Second)
		local.SetDeadline(deadline)
		remote.SetDeadline(deadline)
		tunnels.Add(1)
		io.WriteString(local, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { io.Copy(remote, buf); remote.Close() }()
		io.Copy(local, remote)
	}))
	defer proxy.Close()
	s := newTestServerNoAdapter(t)
	ctx, stop := context.WithTimeout(t.Context(), 35*time.Second)
	defer stop()
	u, _ := url.Parse(proxy.URL)
	codeIP, err := probeEgress(ctx, u)
	if err != nil || tunnels.Load() == 0 {
		t.Fatalf("Go egress unavailable: %v", err)
	}
	before := tunnels.Load()
	route := s.newEgressRoute("muse-app", proxy.URL)
	raw, err := route.adapter.(*muse.Client).ProbeIP(ctx)
	if err != nil {
		t.Fatal("browser egress unavailable", err)
	}
	browserIP, err := parseProbeIP(raw)
	if err != nil || browserIP == "" || tunnels.Load() <= before {
		t.Fatal("browser did not use configured proxy or returned an invalid IP")
	}
	t.Logf("Go and Chromium used fixed proxy, observed IPs match=%t", codeIP == browserIP)
}
