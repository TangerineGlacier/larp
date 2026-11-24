package classify

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func nowMillis() int64 { return time.Now().UnixMilli() }

type timeoutClassifier struct {
	inner contract.Classifier
	d     time.Duration
}

// WithTimeout gives c a time limit per call (a policy's timeout). A call that runs out of
// time fails with a retryable *contract.ProviderError of code network; a context cancelled by
// the caller still returns an error that wraps ctx.Err(). A limit of zero or less returns c.
func WithTimeout(c contract.Classifier, d time.Duration) contract.Classifier {
	if d <= 0 {
		return c
	}
	return &timeoutClassifier{inner: c, d: d}
}

// Classify implements contract.Classifier.
func (t *timeoutClassifier) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	cctx, cancel := context.WithTimeout(ctx, t.d)
	defer cancel()
	res, err := t.inner.Classify(cctx, req)
	if err != nil && ctx.Err() == nil && errors.Is(cctx.Err(), context.DeadlineExceeded) {
		return nil, &contract.ProviderError{
			Message: fmt.Sprintf("classifier timed out after %s", t.d), Code: contract.ErrNetwork, Retryable: true,
		}
	}
	return res, err
}
