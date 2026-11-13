package bifrostx

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/contract"
)

// overflowPatterns recognise a request that is too long for the model's context window. Bifrost does
// not classify these, so they are pi's (packages/ai/src/utils/overflow.ts at ab74d4624).
var overflowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)prompt (?:is )?too long`),
	regexp.MustCompile(`(?i)prompt exceeds max length`),
	regexp.MustCompile(`(?i)request_too_large`),
	regexp.MustCompile(`(?i)input is too long for requested model`),
	regexp.MustCompile(`(?i)exceeds the context window`),
	regexp.MustCompile(`(?i)exceeds (?:the )?(?:model'?s )?maximum context length(?: of [\d,]+ tokens?|\s*\([\d,]+\))`),
	regexp.MustCompile(`(?i)context window exceeded`),
	regexp.MustCompile(`(?i)input token count.*exceeds the maximum`),
	regexp.MustCompile(`(?i)maximum prompt length is \d+`),
	regexp.MustCompile(`(?i)reduce the length of the messages`),
	regexp.MustCompile(`(?i)maximum context length is \d+ tokens`),
	regexp.MustCompile(`(?i)exceeds (?:the )?maximum allowed input length of [\d,]+ tokens?`),
	regexp.MustCompile(`(?i)input \(\d+ tokens\) is longer than the model'?s context length \(\d+ tokens\)`),
	regexp.MustCompile(`(?i)exceeds the limit of \d+`),
	regexp.MustCompile(`(?i)exceeds the available context size`),
	regexp.MustCompile(`(?i)greater than the context length`),
	regexp.MustCompile(`(?i)context window exceeds limit`),
	regexp.MustCompile(`(?i)exceeded model token limit`),
	regexp.MustCompile(`(?i)too large for model with \d+ maximum context length`),
	regexp.MustCompile(`(?i)prompt has [\d,]+ tokens?, but the configured context size is [\d,]+ tokens?`),
	regexp.MustCompile(`(?i)model_context_window_exceeded`),
	regexp.MustCompile(`(?i)prompt too long; exceeded (?:max )?context length`),
	regexp.MustCompile(`(?i)range of input length should be`),
	regexp.MustCompile(`(?i)context[_ ]length[_ ]exceeded`),
	regexp.MustCompile(`(?i)too many tokens`),
	regexp.MustCompile(`(?i)token limit exceeded`),
}

// nonOverflowPatterns exclude rate limits that also match an overflow pattern ("Too many tokens,
// please wait").
var nonOverflowPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(Throttling error|Service unavailable):`),
	regexp.MustCompile(`(?i)rate limit`),
	regexp.MustCompile(`(?i)too many requests`),
}

// isOverflow reports whether an error message and status describe a context overflow.
func isOverflow(msg string, status int) bool {
	if status == 429 { // a rate limit, whatever its text says ("Too many tokens, please wait")
		return false
	}
	for _, p := range nonOverflowPatterns {
		if p.MatchString(msg) {
			return false
		}
	}
	if status == 413 {
		return true
	}
	for _, p := range overflowPatterns {
		if p.MatchString(msg) {
			return true
		}
	}
	return false
}

// providerError maps a Bifrost error to larp's error codes.
func providerError(e *schemas.BifrostError) contract.ProviderError {
	pe := contract.ProviderError{Message: "the provider returned an error", Code: contract.ErrUnknown}
	if e == nil {
		return pe
	}
	var typ, code string
	if e.Type != nil {
		typ = *e.Type
	}
	if f := e.Error; f != nil {
		if f.Message != "" {
			pe.Message = f.Message
		} else if f.Error != nil {
			pe.Message = f.Error.Error()
		}
		if f.Type != nil {
			typ = *f.Type
		}
		if f.Code != nil {
			code = *f.Code
		}
	}
	if e.StatusCode != nil {
		pe.Status = *e.StatusCode
	}
	kind := strings.ToLower(typ + " " + code)
	lower := strings.ToLower(pe.Message)
	switch {
	case isOverflow(pe.Message, pe.Status) || strings.Contains(kind, "context_length"):
		pe.Code = contract.ErrContextOverflow
	case pe.Status == 429 || strings.Contains(kind, "rate_limit") || strings.Contains(lower, "rate limit"):
		pe.Code, pe.Retryable = contract.ErrRateLimit, true
	case pe.Status == 529 || pe.Status == 503 || strings.Contains(kind, "overloaded"):
		pe.Code, pe.Retryable = contract.ErrOverloaded, true
	case pe.Status == 401 || pe.Status == 403 || strings.Contains(kind, "authentication") || strings.Contains(kind, "permission"):
		pe.Code = contract.ErrAuth
	case pe.Status == 408 || pe.Status == 409:
		pe.Code, pe.Retryable = contract.ErrNetwork, true // timeout or conflict: retried, as the provider SDKs do
	case pe.Status == 400 || pe.Status == 404 || pe.Status == 422 || strings.Contains(kind, "invalid_request"):
		pe.Code = contract.ErrInvalidRequest
	case pe.Status >= 500:
		pe.Code, pe.Retryable = contract.ErrNetwork, true
	case pe.Status == 0 && e.Error != nil && e.Error.Error != nil && !errors.Is(e.Error.Error, context.Canceled):
		pe.Code, pe.Retryable = contract.ErrNetwork, true // no HTTP response: the request never got through
	}
	return pe
}
