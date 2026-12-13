//go:build publiccatalog

package compatible

import (
	"net/http"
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
