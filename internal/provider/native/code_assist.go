package native

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

const codeAssistBase = "https://cloudcode-pa.googleapis.com/v1internal"

var assistModel = regexp.MustCompile(`^gemini-[A-Za-z0-9_.-]{1,240}$`)

// The Code Assist usage endpoint returns per-model buckets. Only advertise
// named Gemini buckets. Never infer a model from an aggregate allowance.
func (c *Client) assistUsage(ctx context.Context, cred provider.Credential) ([]provider.ModelInfo, provider.QuotaSnapshot, error) {
	q := provider.QuotaSnapshot{State: "unknown", Message: "Google 未返回可识别的分型号额度"}
	if c.family != "gemini" || cred.Field("mode") != "code_assist" || cred.Field("base_url") != codeAssistBase || cred.Field("project_id") == "" || cred.Field("access_token") == "" {
		return nil, q, provider.ErrUnsupported
	}
	res, err := c.request(ctx, cred, http.MethodPost, codeAssistBase+":retrieveUserQuota", marshal(map[string]string{"project": cred.Field("project_id")}), false)
	if err != nil {
		return nil, q, err
	}
	var doc struct {
		Buckets []struct {
			ModelID           string
			RemainingFraction *float64
			ResetTime         string
			TokenType         string
		}
	}
	if err := decodeResponse(res, &doc); err != nil {
		return nil, q, err
	}
	if len(doc.Buckets) > 4096 {
		return nil, q, fmt.Errorf("Google 额度条目过多")
	}
	seen := map[string]bool{}
	var names []string
	for _, b := range doc.Buckets {
		if !assistModel.MatchString(b.ModelID) {
			continue
		}
		if !seen[b.ModelID] {
			names = append(names, b.ModelID)
			seen[b.ModelID] = true
		}
		if b.RemainingFraction == nil || *b.RemainingFraction < 0 || *b.RemainingFraction > 1 {
			continue
		}
		label := b.ModelID
		switch b.TokenType {
		case "INPUT", "INPUT_TOKENS":
			label += " 输入"
		case "OUTPUT", "OUTPUT_TOKENS":
			label += " 输出"
		}
		remaining := *b.RemainingFraction * 100
		used, total := 100-remaining, 100.
		reset, _ := time.Parse(time.RFC3339, b.ResetTime)
		q.Amounts = append(q.Amounts, provider.QuotaAmount{Label: label, Unit: "%", Remaining: &remaining, Used: &used, Total: &total, ResetAt: reset})
	}
	if len(q.Amounts) > 0 {
		q.State = "ok"
		q.Message = "Google Code Assist 返回的型号额度"
	}
	sort.Strings(names)
	return modelInfos(names), q, nil
}
