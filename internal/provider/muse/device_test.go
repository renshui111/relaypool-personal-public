package muse

import (
	"context"
	"github.com/relaypool/relaypool/internal/provider"
	"github.com/relaypool/relaypool/internal/provider/compatible"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type deviceTransport func(*http.Request) (*http.Response, error)

func (f deviceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func deviceResponse(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func TestNativeDeviceFlow(t *testing.T) {
	polls := 0
	a := &attempt{}
	client := &http.Client{Transport: deviceTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" {
			t.Fatal("wrong method")
		}
		switch r.URL.String() {
		case deviceBase + "authorization/":
			if r.FormValue("client_id") != deviceClientID {
				t.Fatal("missing client ID")
			}
			return deviceResponse(200, `{"device_code":"secret-device","user_code":"123-TEST","verification_uri_complete":"https://auth.meta.com/device?code=123","expires_in":60,"interval":1}`)
		case deviceBase + "token/":
			if r.FormValue("device_code") != "secret-device" || r.FormValue("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" || !strings.Contains(a.progress, "123-TEST") || a.link == "" {
				t.Fatal("incorrect device challenge")
			}
			polls++
			if polls == 1 {
				return deviceResponse(400, `{"error":"authorization_pending"}`)
			}
			return deviceResponse(200, `{"access_token":"grant-ephemeral"}`)
		case keyEndpoint:
			if r.Header.Get("Authorization") != "Bearer grant-ephemeral" {
				t.Fatal("incorrect key exchange")
			}
			return deviceResponse(200, `{"api_key":"inference-only","is_subs_active":true,"subs_usage":{"window":{"used_percent":11.5},"weekly":{"used_percent":33},"email":"private-example"}}`)
		}
		t.Fatal("unexpected URL")
		return nil, nil
	})}
	key, err := pollDevice(t.Context(), client, a)
	if err != nil || key != "inference-only" || a.link != "" || a.progress != "" || polls != 2 {
		t.Fatal("invalid device flow")
	}
	c := testClient(t, code)
	var hits atomic.Int32
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer inference-only" || !r.URL.IsAbs() {
			t.Error("wrong token or missing proxy")
		}
		hits.Add(1)
		switch r.URL.Path {
		case "/muse-code/models":
			io.WriteString(w, `{"data":[{"id":"muse-spark-test"}]}`)
		case "/v1/chat/completions":
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
		default:
			t.Error("unexpected path")
		}
	}))
	defer p.Close()
	c.metaBase = "http://127.0.0.1:1/v1"
	cfg := compatible.Config{ProxyURL: p.URL}
	route := c.Routed(compatible.NewFor(code, "", cfg), cfg)
	payload, err := route.verifyCodeKey(t.Context(), provider.BrowserLoginOptions{}, a, key)
	if err != nil || strings.Contains(string(payload), "grant-ephemeral") {
		t.Fatal("catalog or key validation", err)
	}
	cred, err := route.DecodeCredential(payload)
	if err != nil {
		t.Fatal(err)
	}
	q, err := route.FetchQuota(t.Context(), cred)
	if err != nil || q.State != "ok" || len(q.Amounts) != 2 || *q.Amounts[1].Remaining != 67 || strings.Contains(string(payload), "private-example") {
		t.Fatal("device usage not isolated")
	}
	_, err = route.ChatNonStream(t.Context(), cred, &provider.ChatRequest{Model: "muse-spark-test", Messages: []provider.Message{{Role: "user", Content: []byte(`"hello"`)}}})
	if err != nil || hits.Load() != 2 {
		t.Fatal("chat did not use fixed proxy", err)
	}
}

func TestDeviceProxyOutageAndUntrustedLink(t *testing.T) {
	var hits atomic.Int32
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "auth.meta.com:443" || r.Method != "CONNECT" {
			t.Error("unexpected device request")
		}
		hits.Add(1)
		w.WriteHeader(502)
	}))
	defer p.Close()
	c := testClient(t, code)
	c.proxyURL = p.URL
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if _, err := c.loginCode(ctx, provider.BrowserLoginOptions{}, &attempt{}); err == nil || hits.Load() != 1 {
		t.Fatal("device request not isolated")
	}
	for _, link := range []string{"https://auth.meta.com.example.org", "https://user@auth.meta.com/", "http://auth.meta.com"} {
		client := &http.Client{Transport: deviceTransport(func(r *http.Request) (*http.Response, error) {
			return deviceResponse(200, `{"device_code":"hidden","user_code":"test","verification_uri":"`+link+`","expires_in":60}`)
		})}
		a := &attempt{}
		if _, err := pollDevice(ctx, client, a); err == nil || strings.Contains(err.Error(), "hidden") || a.link != "" {
			t.Fatal("exposed unsafe authorization link")
		}
	}
}
