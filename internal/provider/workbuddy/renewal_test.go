package workbuddy

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentRenewalByRegion(t *testing.T) {
	for _, domain := range []string{"codebuddy.cn", "workbuddy.ai"} {
		t.Run(domain, func(t *testing.T) {
			c := New(Config{})
			var calls atomic.Int32
			c.http.Transport = checkinBusinessTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				time.Sleep(15 * time.Millisecond)
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"access_token":"renewed","refresh_token":"rotated","expires_in":3600}`))}, nil
			})
			cred, e := c.DecodeCredential([]byte(`{"access_token":"old","refresh_token":"initial","uid":"user","domain":"` + domain + `"}`))
			if e != nil {
				t.Fatal(e)
			}
			done := make(chan bool, 20)
			for range 20 {
				go func() {
					v, e := c.Refresh(t.Context(), cred)
					done <- e == nil && v.Field("access_token") == "renewed" && v.Field("refresh_token") == "rotated" && v.Region == cred.Region && time.Until(v.ExpiresAt) > 50*time.Minute
				}()
			}
			for range 20 {
				if !<-done {
					t.Error("renewal failed")
				}
			}
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
		})
	}
}
