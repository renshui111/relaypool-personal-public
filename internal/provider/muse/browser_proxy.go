package muse

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
)

func browserProxy(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Port() == "" || strings.ContainsAny(u.Host, ";,=\\ \t\r\n%") {
		return nil, errors.New("Muse App 代理地址无效")
	}
	switch u.Scheme {
	case "http", "https":
	case "socks5", "socks5h":
		if u.User != nil {
			return nil, errors.New("Chromium 不支持 SOCKS5 用户认证，请使用 HTTP(S) 代理或免密 SOCKS5")
		}
		u.Scheme = "socks5"
	default:
		return nil, errors.New("Muse App 不支持此代理协议")
	}
	return u, nil
}

// Chrome ignores URL userinfo in --proxy-server. Answer only the browser's
// proxy challenge. An origin's HTTP authentication must never get this secret.
func browserProxyAuth(tab context.Context, u *url.URL) error {
	password, _ := u.User.Password()
	attempts := map[fetch.RequestID]bool{}
	chromedp.ListenTarget(tab, func(event any) {
		switch ev := event.(type) {
		case *fetch.EventRequestPaused:
			go func() { _ = chromedp.Run(tab, fetch.ContinueRequest(ev.RequestID)) }()
		case *fetch.EventAuthRequired:
			response := &fetch.AuthChallengeResponse{Response: fetch.AuthChallengeResponseResponseCancelAuth}
			if ev.AuthChallenge != nil && ev.AuthChallenge.Source == fetch.AuthChallengeSourceProxy && !attempts[ev.RequestID] {
				attempts[ev.RequestID] = true
				response.Response = fetch.AuthChallengeResponseResponseProvideCredentials
				response.Username = u.User.Username()
				response.Password = password
			}
			go func() { _ = chromedp.Run(tab, fetch.ContinueWithAuth(ev.RequestID, response)) }()
		}
	})
	return chromedp.Run(tab, fetch.Enable().WithHandleAuthRequests(true))
}

// Probe with the same browser flags but a disposable, empty profile. Never
// open a third-party IP service in the user's authorized Muse profile.
func (c *Client) ProbeIP(ctx context.Context) ([]byte, error) {
	if c.Family() != app || c.proxyURL == "" {
		return nil, errors.New("需要固定的 Muse App 出口")
	}
	dir, err := os.MkdirTemp("", "relaypool-muse-ip-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var body string
	err = c.browser(ctx, dir, true, "https://api.ipify.org?format=json", func(tab context.Context) error {
		return chromedp.Run(tab, chromedp.Evaluate(`location.href==='https://api.ipify.org/?format=json' ? (document.querySelector('pre')?.textContent || document.body.innerText).slice(0,1025) : ""`, &body))
	})
	return []byte(body), err
}
