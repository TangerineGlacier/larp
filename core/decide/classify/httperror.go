package classify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
)

// httpError classifies an HTTP failure with the same codes as bifrostx: rate limit and
// overload and network failures are retryable; auth and bad requests are not.
func httpError(label string, status int, body []byte) *contract.ProviderError {
	pe := &contract.ProviderError{Status: status, Code: contract.ErrUnknown}
	pe.Message = fmt.Sprintf("%s returned %d", label, status)
	if detail := errorDetail(body); detail != "" {
		pe.Message += ": " + detail
	}
	switch {
	case status == http.StatusTooManyRequests:
		pe.Code, pe.Retryable = contract.ErrRateLimit, true
	case status == 529 || status == http.StatusServiceUnavailable:
		pe.Code, pe.Retryable = contract.ErrOverloaded, true
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		pe.Code = contract.ErrAuth
	case status == http.StatusRequestTimeout || status == http.StatusConflict:
		pe.Code, pe.Retryable = contract.ErrNetwork, true
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity ||
		status == http.StatusRequestEntityTooLarge:
		pe.Code = contract.ErrInvalidRequest
	case status >= 500:
		pe.Code, pe.Retryable = contract.ErrNetwork, true
	}
	return pe
}

// errorDetail pulls a message out of the usual error body shapes ({"error":{"message":…}},
// {"error":"…"}, {"message":"…"}), and falls back to the start of the body text.
func errorDetail(body []byte) string {
	body = []byte(strings.TrimSpace(string(body)))
	if len(body) == 0 {
		return ""
	}
	var v struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  string          `json:"detail"`
	}
	if json.Unmarshal(body, &v) == nil {
		var inner struct {
			Message string `json:"message"`
		}
		var s string
		switch {
		case json.Unmarshal(v.Error, &inner) == nil && inner.Message != "":
			return inner.Message
		case json.Unmarshal(v.Error, &s) == nil && s != "":
			return s
		case v.Message != "":
			return v.Message
		case v.Detail != "":
			return v.Detail
		}
	}
	text := string(body)
	if len(text) > 200 {
		cut := 200
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + "…"
	}
	return text
}

// networkError describes a request that never got an HTTP response.
func networkError(label string, err error) *contract.ProviderError {
	return &contract.ProviderError{
		Message: fmt.Sprintf("%s request failed: %v", label, err), Code: contract.ErrNetwork, Retryable: true,
	}
}

// badReply describes an HTTP 200 whose body is not a usable answer: the server broke the
// protocol, which retrying the same request will not fix.
func badReply(label, format string, args ...any) *contract.ProviderError {
	return &contract.ProviderError{
		Message: label + " returned an invalid reply: " + fmt.Sprintf(format, args...), Code: contract.ErrUnknown,
	}
}
