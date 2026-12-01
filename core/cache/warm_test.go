package cache

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// fakeClock runs timers by hand.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at      time.Time
	fn      func()
	stopped bool
}

func newClock() *fakeClock { return &fakeClock{now: time.Unix(1_800_000_000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, fn func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{at: c.now.Add(d), fn: fn}
	c.timers = append(c.timers, t)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		was := !t.stopped
		t.stopped = true
		return was
	}
}

// advance moves the clock and runs the timers that are due, in order.
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.at.After(c.now) {
			t.stopped = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.fn()
	}
}

func (c *fakeClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped {
			n++
		}
	}
	return n
}

// warmProvider answers every request with one token and the usage given, recording requests.
type warmProvider struct {
	mu   sync.Mutex
	reqs []*contract.Request
	cost float64
	// noCost: the provider reports no cost (Gemini over Bifrost), so it comes from pricing,
	// the model's price list, which may be nil (a local model).
	noCost  bool
	pricing *contract.ModelPricing
}

func (p *warmProvider) Info() contract.ModelInfo {
	return contract.ModelInfo{Provider: "anthropic", ID: "claude-test", Pricing: p.pricing}
}

func (p *warmProvider) Stream(_ context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	p.mu.Unlock()
	ch := make(chan contract.ProviderEvent, 3)
	read, total := int64(5000), p.cost
	patch := contract.UsagePatch{CacheReadTokens: &read, Cost: &contract.Cost{Total: total, TotalFromProvider: true}}
	if p.noCost {
		patch.Cost = nil
	}
	ch <- &contract.StreamUsage{Usage: patch}
	ch <- &contract.StreamDone{StopReason: contract.StopEndTurn}
	close(ch)
	return ch
}

func (p *warmProvider) requests() []*contract.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*contract.Request(nil), p.reqs...)
}

type rig struct {
	clock   *fakeClock
	p       *warmProvider
	w       *Warmer
	st      *warmState
	entries []json.RawMessage
}

func newRig(t *testing.T, maxSpend float64) *rig {
	t.Helper()
	r := &rig{clock: newClock(), p: &warmProvider{cost: 0.01}}
	r.w = &Warmer{
		MaxSpend: maxSpend, Now: r.clock.Now, AfterFunc: r.clock.AfterFunc,
		Open: func(string, string) (contract.Provider, error) { return r.p, nil },
	}
	r.st = r.w.newState(func(_ context.Context, typ string, data json.RawMessage) error {
		if typ == WarmEntry {
			r.entries = append(r.entries, data)
		}
		return nil
	})
	return r
}

// request is a real request the agent sends, at the current time, and the run ending.
func (r *rig) request() {
	req := &contract.Request{Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hello"}}}}, MaxOutputTokens: 4096}
	r.st.sent(req, contract.TurnInfo{Model: r.p.Info()})
	r.st.event(&contract.AgentEnd{})
}

// After a request, the prefix is refreshed shortly before it expires, with one output token;
// the cost is recorded.
func TestWarmsBeforeTheCacheExpires(t *testing.T) {
	r := newRig(t, 1)
	r.request()
	r.clock.advance(DefaultTTL - DefaultLead - time.Second)
	if len(r.p.requests()) != 0 {
		t.Fatal("warmed too early")
	}
	r.clock.advance(time.Second)
	reqs := r.p.requests()
	if len(reqs) != 1 || reqs[0].MaxOutputTokens != 1 || reqs[0].Messages[0].(*contract.UserMessage).Content.Text() != "hello" {
		t.Fatalf("warm requests %+v", reqs)
	}
	if len(r.entries) != 1 {
		t.Fatalf("%d entries", len(r.entries))
	}
	var e warmRecord
	if err := json.Unmarshal(r.entries[0], &e); err != nil || e.Provider != "anthropic" || e.Usage.CacheReadTokens != 5000 || e.Usage.Cost == nil || e.Usage.Cost.Total != 0.01 {
		t.Errorf("entry %s (%v)", r.entries[0], err)
	}
}

// Without word from the host, the user is idle from the end of the run: one refresh fits in the
// TTL, the next would not, so warming stops.
func TestStopsOnceTheUserIsIdleLongerThanTheTTL(t *testing.T) {
	r := newRig(t, 1)
	r.request()
	for range 5 {
		r.clock.advance(DefaultTTL - DefaultLead)
	}
	if n := len(r.p.requests()); n != 1 {
		t.Errorf("%d warm requests, want 1", n)
	}
	if r.clock.pending() != 0 {
		t.Errorf("%d timers left", r.clock.pending())
	}
}

// While the host says the user is typing, warming goes on.
func TestKeepsWarmingWhileTheUserIsActive(t *testing.T) {
	r := newRig(t, 1)
	r.request()
	for range 4 {
		r.clock.advance(DefaultTTL - DefaultLead - 10*time.Second)
		r.w.Active()
		r.clock.advance(10 * time.Second)
	}
	if n := len(r.p.requests()); n != 4 {
		t.Errorf("%d warm requests, want 4", n)
	}
}

// Warming stops before the spend limit: a refresh is sent only if the last one's cost still fits.
func TestStopsAtTheSpendLimit(t *testing.T) {
	r := newRig(t, 0.025) // room for two refreshes at 0.01, not a third
	r.request()
	for range 6 {
		r.clock.advance(DefaultTTL - DefaultLead - 10*time.Second)
		r.w.Active()
		r.clock.advance(10 * time.Second)
	}
	if n := len(r.p.requests()); n != 2 {
		t.Errorf("%d warm requests, want 2", n)
	}
	if spent := r.st.spentUSD(); spent > 0.025 {
		t.Errorf("spent %v", spent)
	}
}

// A real request moves the schedule; no refresh is sent while a run is going on.
func TestRealRequestsReplaceTheSchedule(t *testing.T) {
	r := newRig(t, 1)
	r.request()
	r.clock.advance(time.Minute)
	r.st.event(&contract.AgentStart{})
	r.st.sent(&contract.Request{Messages: contract.Messages{&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "second"}}}}}, contract.TurnInfo{Model: r.p.Info()})
	r.clock.advance(DefaultTTL - DefaultLead) // the second request's refresh is due, but the run goes on
	if n := len(r.p.requests()); n != 0 {
		t.Errorf("warmed during a run: %d", n)
	}
	r.st.event(&contract.AgentEnd{})
	r.request()
	r.clock.advance(DefaultTTL - DefaultLead)
	reqs := r.p.requests()
	if len(reqs) != 1 || reqs[0].Messages[0].(*contract.UserMessage).Content.Text() != "hello" {
		t.Errorf("warm requests %d", len(reqs))
	}
}

// Off by default: no limit, no warming. A closed session stops the timer.
func TestOffByDefaultAndStopsOnClose(t *testing.T) {
	r := newRig(t, 0)
	r.request()
	r.clock.advance(DefaultTTL - DefaultLead) // when a refresh would be due, the user still active
	if len(r.p.requests()) != 0 || r.clock.pending() != 0 {
		t.Errorf("warmed with no limit")
	}
	r = newRig(t, 1)
	r.request()
	r.st.close()
	r.clock.advance(DefaultTTL - DefaultLead)
	// A timer that fired just as the session closed must not send either.
	r.st.refresh(r.st.gen)
	if len(r.p.requests()) != 0 {
		t.Error("warmed after close")
	}
}

// The TTL follows the setting: a 1h cache is refreshed after 1h minus the lead.
func TestOneHourTTL(t *testing.T) {
	r := newRig(t, 1)
	r.w.TTL = time.Hour
	r.request()
	r.clock.advance(time.Hour - DefaultLead - time.Second)
	if len(r.p.requests()) != 0 {
		t.Fatal("warmed too early for 1h")
	}
	r.clock.advance(time.Second)
	if len(r.p.requests()) != 1 {
		t.Error("did not warm at 1h")
	}
}

// A provider that reports no cost (Gemini over Bifrost, in the live runs) is priced from the
// model's price list: the entry records that cost, and the spend limit counts it. The live run's
// entry said $0 although the replies around it cost about $0.001 each.
func TestPriceListCostIsRecordedAndCounted(t *testing.T) {
	r := newRig(t, 0.025)
	r.p.noCost = true
	r.p.pricing = &contract.ModelPricing{CacheReadPerMTok: 2} // 5000 cached tokens: $0.01
	r.request()
	for range 6 {
		r.clock.advance(DefaultTTL - DefaultLead - 10*time.Second)
		r.w.Active()
		r.clock.advance(10 * time.Second)
	}
	if n := len(r.p.requests()); n != 2 {
		t.Errorf("%d warm requests, want 2 within $0.025", n)
	}
	if len(r.entries) == 0 {
		t.Fatal("no entry")
	}
	var e warmRecord
	if err := json.Unmarshal(r.entries[0], &e); err != nil || e.Usage.Cost == nil || e.Usage.Cost.Total != 0.01 {
		t.Errorf("entry %s (%v)", r.entries[0], err)
	}
}

// A model without a price list and a provider that reports no cost (a local model) warms at no
// counted cost, without crashing the timer's goroutine.
func TestUnpricedModelWarmsWithoutCost(t *testing.T) {
	r := newRig(t, 0.025)
	r.p.noCost = true
	r.request()
	r.clock.advance(DefaultTTL - DefaultLead)
	if n := len(r.p.requests()); n != 1 || len(r.entries) != 1 {
		t.Fatalf("%d warm requests, %d entries", n, len(r.entries))
	}
	if spent := r.st.spentUSD(); spent != 0 {
		t.Errorf("spent %v", spent)
	}
}
