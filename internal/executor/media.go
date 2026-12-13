package executor

import (
	"context"
	"github.com/relaypool/relaypool/internal/pool"
	"github.com/relaypool/relaypool/internal/provider"
)

// Media operations use normal admission and failure accounting. Do not retry a
// potentially billable submission, or mark a queued job as a chat success.
func (e *Executor) Media(ctx context.Context, req Request, in provider.MediaRequest) (*Result, error) {
	req.SingleAttempt = true
	return e.execute(ctx, req, func(ctx context.Context, item pool.Item, p provider.Provider, _ int) (*Result, *pool.Classified, error) {
		adapter, ok := p.(provider.MediaProvider)
		if !ok {
			err := provider.MediaInvalid("渠道未接入媒体接口")
			return nil, e.classify(item, req, err), err
		}
		cred, err := e.credentialForContext(ctx, item.ID)
		if err != nil {
			return nil, e.credentialFailure(item, req, err), err
		}
		out, err := adapter.GenerateMedia(ctx, cred, in)
		if err != nil {
			return nil, e.classify(item, req, err), err
		}
		result := &Result{Media: out, Model: in.Model}
		if out.Content != nil {
			result.Stream = &provider.Stream{Body: out.Content, ContentType: out.Mime}
		}
		return result, nil, nil
	})
}
