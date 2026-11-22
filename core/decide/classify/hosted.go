package classify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// hosted is what the HTTP decision APIs (SystemOne, Gemini) share: one JSON POST, bounded by
// the caller's context, with every failure classified.
type hosted struct {
	// label names the API in errors.
	label string
	// client sends the request; nil means http.DefaultClient.
	client *http.Client
	// timeout is the backend's own bound, already applied to ctx by the caller; it is here
	// to tell that timeout apart from the caller's cancellation.
	timeout time.Duration
	// httpError, when set, replaces httpError for a non-2xx reply.
	httpError func(status int, body []byte) *contract.ProviderError
}

// post sends body to endpoint with header (and a JSON content type) and returns the body of a
// 2xx reply. The caller's cancellation is an error that wraps ctx.Err(); the backend's own
// timeout is a retryable network error; an HTTP error is classified as bifrostx does.
func (h hosted) post(ctx context.Context, endpoint string, body []byte, header http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	req.Header.Set("Content-Type", "application/json")
	for k, vs := range header {
		req.Header[k] = vs
	}
	client := h.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, h.transportError(ctx, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return nil, h.transportError(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if h.httpError != nil {
			return nil, h.httpError(resp.StatusCode, data)
		}
		return nil, httpError(h.label, resp.StatusCode, data)
	}
	return data, nil
}

// transportError reports a failed send or read: the caller's cancellation as an error that
// wraps ctx.Err(), our own timeout as a retryable network error, and anything else as a
// network error.
func (h hosted) transportError(ctx context.Context, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		if errors.Is(cerr, context.DeadlineExceeded) && h.timeout > 0 {
			return &contract.ProviderError{
				Message: fmt.Sprintf("%s request timed out after %s", h.label, h.timeout), Code: contract.ErrNetwork, Retryable: true,
			}
		}
		return fmt.Errorf("%s: %w", h.label, cerr)
	}
	return networkError(h.label, err)
}
