package classify

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// splitParallel is how many parts of one request are sent at once.
const splitParallel = 4

// classifyFunc sends one request to a backend.
type classifyFunc func(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error)

// splitState remembers, for one backend, the largest number of questions a request may carry
// after the server refused a larger one, so later requests are split before they are sent. The
// zero value knows no limit.
type splitState struct{ fits atomic.Int64 }

// limit returns the remembered size, or 0 when there is none.
func (s *splitState) limit() int { return int(s.fits.Load()) }

// refused records that a request of n questions was too large.
func (s *splitState) refused(n int) {
	fit := int64(max(n/2, 1))
	for {
		cur := s.fits.Load()
		if cur != 0 && cur <= fit {
			return
		}
		if s.fits.CompareAndSwap(cur, fit) {
			return
		}
	}
}

// classifySplit sends req in parts when it has to, and merges the parts' answers and usage into
// one result. A part carries at most max questions (no limit when max is 0 or less) and at most
// what the server took before; a part the server refuses as too large is halved, down to one
// question, and the backend remembers the size. Parts are sent splitParallel at a time.
//
// A local server such as llama.cpp's refuses a request whose prompt is larger than its batch
// size, and a hook can ask many questions at once (the tools hook up to 16, the skills hook one
// per skill).
func classifySplit(ctx context.Context, req *contract.ClassifyRequest, max int, st *splitState, once classifyFunc) (*contract.ClassifyResult, error) {
	start := time.Now()
	once = limitConcurrency(once, splitParallel)
	ids := slices.Sorted(maps.Keys(req.Questions))
	limit := max
	if l := st.limit(); l > 0 && (limit <= 0 || l < limit) {
		limit = l
	}
	if limit <= 0 || len(ids) <= limit {
		return classifyHalving(ctx, req, ids, st, once)
	}
	parts, err := classifyParts(ctx, req, slices.Collect(slices.Chunk(ids, limit)), st, once)
	if err != nil {
		return nil, err
	}
	return mergeResults(parts, time.Since(start)), nil
}

// classifyHalving sends the questions ids of req, halving them while the server says the
// request is too large.
func classifyHalving(ctx context.Context, req *contract.ClassifyRequest, ids []string, st *splitState, once classifyFunc) (*contract.ClassifyResult, error) {
	start := time.Now()
	res, err := once(ctx, subRequest(req, ids))
	if err == nil || len(ids) < 2 || !tooLarge(err) || ctx.Err() != nil {
		return res, err
	}
	st.refused(len(ids))
	mid := len(ids) / 2
	parts, err := classifyParts(ctx, req, [][]string{ids[:mid], ids[mid:]}, st, once)
	if err != nil {
		return nil, err
	}
	return mergeResults(parts, time.Since(start)), nil
}

// limitConcurrency lets at most n calls of once run at a time. Each request holds a slot only
// while it is sent, not while its halves are.
func limitConcurrency(once classifyFunc, n int) classifyFunc {
	sem := make(chan struct{}, n)
	return func(ctx context.Context, r *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
		defer func() { <-sem }()
		return once(ctx, r)
	}
}

// classifyParts sends each group of questions as its own request (halving any the server
// refuses as too large) and returns the results in the groups' order. The first error cancels
// the rest.
func classifyParts(ctx context.Context, req *contract.ClassifyRequest, groups [][]string, st *splitState, once classifyFunc) ([]*contract.ClassifyResult, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	results := make([]*contract.ClassifyResult, len(groups))
	var wg sync.WaitGroup
	for i, g := range groups {
		wg.Go(func() {
			res, err := classifyHalving(ctx, req, g, st, once)
			if err != nil {
				cancel(err)
				return
			}
			results[i] = res
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return results, nil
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

// mergeResults joins the results of parts of one request: every answer, the summed usage, the
// time the whole took, and the first part's backend names and time. A part that is not
// calibrated makes the whole result uncalibrated.
func mergeResults(parts []*contract.ClassifyResult, took time.Duration) *contract.ClassifyResult {
	if len(parts) == 1 {
		return parts[0]
	}
	out := *parts[0]
	out.Answers = contract.Answers{}
	out.Usage, out.Uncalibrated = nil, false
	out.DurationMs = took.Milliseconds()
	for _, p := range parts {
		maps.Copy(out.Answers, p.Answers)
		out.Usage = addUsagePtr(out.Usage, p.Usage)
		out.Uncalibrated = out.Uncalibrated || p.Uncalibrated
	}
	return &out
}
