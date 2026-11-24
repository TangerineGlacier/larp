package routeeval

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Limit is a provider's request budget per minute, as free tiers state it.
type Limit struct {
	// RPM is requests per minute and TPM tokens per minute (input plus output); 0 means no limit.
	RPM, TPM int
}

// Limiter spaces requests to stay under a Limit over a sliding minute. Tokens are counted when a
// request is sent, from an estimate (a quarter of the request's JSON size), and corrected to the
// usage the provider reports when the response ends. It is safe for concurrent use.
type Limiter struct {
	limit  Limit
	window time.Duration
	now    func() time.Time
	sleep  func(context.Context, time.Duration) error

	mu   sync.Mutex
	sent []spent
}

type spent struct {
	at     time.Time
	tokens int
}

// NewLimiter returns a limiter for l over a one-minute window.
func NewLimiter(l Limit) *Limiter {
	return &Limiter{limit: l, window: time.Minute, now: time.Now, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Wait blocks until a request of about tokens tokens fits the budget, records it, and returns when
// it was sent, to correct with Settle. A request larger than the whole TPM budget waits for an
// empty window and then goes alone.
func (l *Limiter) Wait(ctx context.Context, tokens int) (time.Time, error) {
	for {
		l.mu.Lock()
		now := l.now()
		l.prune(now)
		total := 0
		for _, s := range l.sent {
			total += s.tokens
		}
		rpmOK := l.limit.RPM <= 0 || len(l.sent) < l.limit.RPM
		tpmOK := l.limit.TPM <= 0 || total+tokens <= l.limit.TPM || len(l.sent) == 0
		if rpmOK && tpmOK {
			l.sent = append(l.sent, spent{at: now, tokens: tokens})
			l.mu.Unlock()
			return now, nil
		}
		// Wait for the oldest request to leave the window.
		wait := l.sent[0].at.Add(l.window).Sub(now) + 10*time.Millisecond
		l.mu.Unlock()
		if err := l.sleep(ctx, wait); err != nil {
			return time.Time{}, err
		}
	}
}

// Settle replaces the estimate of the request sent at at with its actual token count. A request
// that has left the window is ignored.
func (l *Limiter) Settle(at time.Time, tokens int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.sent {
		if l.sent[i].at.Equal(at) {
			l.sent[i].tokens = tokens
			return
		}
	}
}

func (l *Limiter) prune(now time.Time) {
	i := 0
	for i < len(l.sent) && !l.sent[i].at.Add(l.window).After(now) {
		i++
	}
	l.sent = l.sent[i:]
}

// Limited wraps a provider so its requests go through a Limiter, and reports itself under another
// provider name, so the eval can register it next to the real one (provider names are
// registered once). It also retries a response that fails with a retryable error before any
// content, with longer waits than the provider's own retries: free tiers stay overloaded for
// minutes.
type Limited struct {
	inner   contract.Provider
	name    string
	limiter *Limiter
	// Retries is how often a response that failed before any content is retried, and
	// RetryDelay the first wait (doubling each time, up to 8 times it).
	Retries    int
	RetryDelay time.Duration
}

// NewLimited returns p behind limiter, named name, retrying 4 times from 15 seconds.
func NewLimited(p contract.Provider, name string, limiter *Limiter) *Limited {
	return &Limited{inner: p, name: name, limiter: limiter, Retries: 4, RetryDelay: 15 * time.Second}
}

// Info implements contract.Provider: the inner model's description under the wrapper's name.
func (p *Limited) Info() contract.ModelInfo {
	info := p.inner.Info()
	info.Provider = p.name
	return info
}

// Stream implements contract.Provider: it waits for the budget, then streams the inner
// provider's response, and settles the request's token count from its usage. A retryable error
// before any content is retried after a wait, reported as a StreamRetry.
func (p *Limited) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	out := make(chan contract.ProviderEvent, 16)
	go func() {
		defer close(out)
		started := false
		for attempt := 0; ; attempt++ {
			retry, ok := p.attempt(ctx, req, out, &started, attempt < p.Retries)
			if !ok {
				return
			}
			delay := min(p.RetryDelay<<attempt, 8*p.RetryDelay)
			select {
			case out <- &contract.StreamRetry{Attempt: attempt + 1, DelayMs: delay.Milliseconds(), Error: retry}:
			case <-ctx.Done():
				return
			}
			if err := p.limiter.sleep(ctx, delay); err != nil {
				return
			}
		}
	}()
	return out
}

// attempt streams one inner response to out. It returns ok true and the error when the response
// failed before any content with a retryable error and canRetry is set; the error is then not
// sent. StreamStart is sent once over all attempts.
func (p *Limited) attempt(ctx context.Context, req *contract.Request, out chan<- contract.ProviderEvent, started *bool, canRetry bool) (contract.ProviderError, bool) {
	at, err := p.limiter.Wait(ctx, estimateTokens(req))
	if err != nil {
		// The last event of the stream, into a buffered channel: sent even though ctx is done.
		out <- &contract.StreamError{Error: contract.ProviderError{Message: "waiting for the rate limit: " + err.Error(), Code: contract.ErrRateLimit}}
		return contract.ProviderError{}, false
	}
	ch := p.inner.Stream(ctx, req)
	defer func() {
		go func() {
			for range ch { // let the inner provider finish and close
			}
		}()
	}()
	var usage contract.Usage
	defer func() {
		if n := usage.InputTokens + usage.CacheReadTokens + usage.OutputTokens; n > 0 {
			p.limiter.Settle(at, int(n))
		}
	}()
	content := false
	for e := range ch {
		switch e := e.(type) {
		case *contract.StreamStart:
			if *started {
				continue
			}
			*started = true
		case *contract.StreamUsage:
			usage = e.Usage.Apply(usage)
		case *contract.StreamRetry:
		case *contract.StreamError:
			if canRetry && !content && e.Error.Retryable {
				return e.Error, true
			}
		default:
			content = true
		}
		if !send(ctx, out, e) {
			return contract.ProviderError{}, false
		}
	}
	return contract.ProviderError{}, false
}

func send(ctx context.Context, out chan<- contract.ProviderEvent, e contract.ProviderEvent) bool {
	select {
	case out <- e:
		return true
	case <-ctx.Done():
		return false
	}
}

// estimateTokens guesses a request's input tokens as a quarter of its JSON size.
func estimateTokens(req *contract.Request) int {
	b, err := json.Marshal(req)
	if err != nil {
		return 0
	}
	return len(b) / 4
}
