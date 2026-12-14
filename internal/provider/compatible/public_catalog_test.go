//go:build publiccatalog

package compatible

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// Explicit opt-in. Request only public catalogs, without using a stored account,
// a key, cookies or the gateway's runtime configuration.
func TestPublicCatalogs(t *testing.T) {
	for _, family := range []string{"opencode-zen", "opencode-go", "command-code", "cline", "openrouter", "huggingface", "chutes", "deepinfra", "novita", "nvidia", "ollama-cloud", "sambanova"} {
		t.Run(family, func(t *testing.T) {
			p := profileFor(family)
			if p.DefaultBaseURL == "" || p.ModelsRequired {
				t.Fatal("missing discovery endpoint")
			}
			client := NewFor(family, p.DefaultBaseURL, Config{Timeout: 20 * time.Second})
			client.http.Transport = publicCatalogTransport{client.http.Transport}
			cred := provider.Credential{Provider: family, Fields: map[string]string{"base_url": p.DefaultBaseURL}}
			models, err := client.FetchCatalog(t.Context(), cred)
			if err != nil {
				t.Fatal(err)
			}
			if len(models) == 0 {
				t.Fatal("empty catalog")
			}
			var context, images, tools, reasoning int
			for _, m := range models {
				if m.ContextWindow > 0 {
					context++
				}
				if m.Images {
					images++
				}
				if m.Tools {
					tools++
				}
				if m.Reasoning {
					reasoning++
				}
			}
			t.Logf("models=%d context=%d images=%d tools=%d reasoning=%d", len(models), context, images, tools, reasoning)
		})
	}
}

type publicCatalogTransport struct{ http.RoundTripper }

func (p publicCatalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header = make(http.Header)
	return p.RoundTripper.RoundTrip(r)
}

// Public endpoint diagnostics are informational: a 401 is evidence of an
// authentication requirement, not evidence that any stored account works.
func TestCatalogInventory(t *testing.T) {
	for _, p := range Profiles() {
		if !strings.HasPrefix(p.DefaultBaseURL, "https://") || strings.Contains(p.DefaultBaseURL, "{") {
			continue
		}
		t.Run(p.ID, func(t *testing.T) {
			t.Parallel()
			client := NewFor(p.ID, p.DefaultBaseURL, Config{Timeout: 10 * time.Second})
			client.http.Transport = publicCatalogTransport{client.http.Transport}
			cred := provider.Credential{Provider: p.ID, Fields: map[string]string{"base_url": p.DefaultBaseURL}}
			m, e := client.FetchCatalog(t.Context(), cred)
			status := "public"
			if e != nil || len(m) == 0 {
				status = "unconfirmed"
				if f, ok := provider.AsFailure(e); ok {
					status = fmt.Sprintf("HTTP-%d", f.Status)
				}
			}
			t.Logf("catalog-result %s %s %d", p.ID, status, len(m))
		})
	}
}

// Read-only discovery without gateway or account credentials. Both public
// catalog generations should be usable with their own path conventions.
func TestPublicMuseOpenCode(t *testing.T) {
	for _, tc := range []struct{ family, path string }{
		{"opencode-zen", "/inference/v1"}, {"opencode-go", "/inference/go/v1"},
		{"opencode-zen", "/zen/v1"}, {"opencode-go", "/zen/go/v1"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			base := "https://opencode.ai" + tc.path
			c := NewFor(tc.family, base, Config{Timeout: 20 * time.Second})
			c.http.Transport = publicCatalogTransport{c.http.Transport}
			cred := provider.Credential{Provider: tc.family, Fields: map[string]string{"base_url": base}}
			models, err := c.FetchCatalog(t.Context(), cred)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, m := range models {
				if !strings.HasPrefix(m.NativeModel, "muse-") {
					continue
				}
				client, _, err := c.route(cred, m.NativeModel)
				if err != nil || client != c.routes.openai {
					t.Fatal("wrong Muse protocol")
				}
				names = append(names, m.NativeModel)
			}
			if len(names) == 0 {
				t.Fatal("no public Muse models")
			}
			t.Logf("public Muse IDs: %v", names)
		})
	}
}
