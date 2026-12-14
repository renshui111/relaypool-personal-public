package muse

import (
	"context"
	"github.com/chromedp/chromedp"
	"os"
	"testing"
	"time"
)

// Explicit opt-in. Opens the real public landing page in a new temporary
// profile. Never clicks login, submits a form, reads cookies or signs in.
func TestAppPublicLoginWindow(t *testing.T) {
	if os.Getenv("RELAYPOOL_TEST_MUSE_LANDING") != "1" {
		t.Skip("requires interactive Chromium and public Muse website")
	}
	c := testClient(t, app)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	err := c.page(ctx, newID()[:32], true, func(tab context.Context) error {
		var shown bool
		if err := chromedp.Run(tab, chromedp.Poll(`location.origin==="https://muse.ai" && document.visibilityState==="visible" && window.outerWidth>0 &&
 [...document.querySelectorAll("button, a")].some(x=>x.offsetWidth>0 && /^(Log in|Sign in|登录|登入|登陆)/i.test(x.innerText.trim()))`, &shown, chromedp.WithPollingTimeout(22*time.Second))); err != nil {
			return err
		}
		if !shown {
			t.Fatal("login page not visible")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
