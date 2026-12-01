package classify

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// classifyFunc sends one request to a backend.
type classifyFunc func(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error)

// classifySplit sends req through once in parts: at most max questions each (no limit when max
// is 0 or less), and a part the server refuses as too large is halved and sent again, down to
// one question. A local server such as llama.cpp's refuses a request whose prompt is larger
// than its batch size, and a hook can ask many questions at once (the tools hook up to 16, the
// skills hook one per skill). The parts' answers and usage are merged into one result.
func classifySplit(ctx context.Context, req *contract.ClassifyRequest, max int, once classifyFunc) (*contract.ClassifyResult, error) {
	ids := slices.Sorted(maps.Keys(req.Questions))
	if max <= 0 || len(ids) <= max {
		return classifyHalving(ctx, req, ids, once)
	}
	var parts []*contract.ClassifyResult
	for chunk := range slices.Chunk(ids, max) {
		res, err := classifyHalving(ctx, req, chunk, once)
		if err != nil {
			return nil, err
		}
		parts = append(parts, res)
	}
	return mergeResults(parts), nil
}

// classifyHalving sends the questions ids of req, halving them while the server says the
// request is too large.
func classifyHalving(ctx context.Context, req *contract.ClassifyRequest, ids []string, once classifyFunc) (*contract.ClassifyResult, error) {
	res, err := once(ctx, subRequest(req, ids))
	if err == nil || len(ids) < 2 || !tooLarge(err) || ctx.Err() != nil {
		return res, err
	}
	mid := len(ids) / 2
	first, err := classifyHalving(ctx, req, ids[:mid], once)
	if err != nil {
		return nil, err
	}
	second, err := classifyHalving(ctx, req, ids[mid:], once)
	if err != nil {
		return nil, err
	}
	return mergeResults([]*contract.ClassifyResult{first, second}), nil
}

// tooLarge reports whether a backend refused a request for its size: HTTP 413, or a server
// message saying the input is too large or exceeds the context (llama.cpp: "input (2118 tokens)
// is too large to process. increase the physical batch size").
func tooLarge(err error) bool {
	var pe *contract.ProviderError
	if !errors.As(err, &pe) {
		return false
	}
	if pe.Status == http.StatusRequestEntityTooLarge {
		return true
	}
	msg := strings.ToLower(pe.Message)
	return strings.Contains(msg, "too large") || strings.Contains(msg, "exceeds the available context") ||
		strings.Contains(msg, "context length") || strings.Contains(msg, "context size")
}

// mergeResults joins the results of parts of one request: every answer, the summed usage and
// duration, and the first part's backend names and time. A part that is not calibrated makes
// the whole result uncalibrated.
func mergeResults(parts []*contract.ClassifyResult) *contract.ClassifyResult {
	if len(parts) == 1 {
		return parts[0]
	}
	out := *parts[0]
	out.Answers = contract.Answers{}
	out.Usage, out.DurationMs, out.Uncalibrated = nil, 0, false
	for _, p := range parts {
		maps.Copy(out.Answers, p.Answers)
		out.Usage = addUsagePtr(out.Usage, p.Usage)
		out.DurationMs += p.DurationMs
		out.Uncalibrated = out.Uncalibrated || p.Uncalibrated
	}
	return &out
}
