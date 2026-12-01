package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// DefaultLead is how long before the prefix expires (DefaultTTL, unless the hints ask for "1h")
// it is refreshed.
const DefaultLead = 30 * time.Second

// WarmEntry is the custom entry each refresh writes: {"provider", "model", "usage"}, so its cost
// can be counted (pi writes a usage entry of kind "cache_warm"; extensions can only write
// custom entries).
const WarmEntry = "larp.cache_warm"

// Warmer keeps a session's cached prompt prefix warm while the user is likely to send another
// message (CORE-115, after pi's cache-warmer.ts): shortly before the cache would expire, it sends
// the last request again with a one-token output cap, which reads the prefix and so renews it.
//
// It warms only while the next request is likely: the user has been idle for less than the TTL
// since the last run ended or since the host last called Active (a TUI or RPC host calls it
// while the user types). It stops before the spend limit: a refresh is sent only while what was
// spent plus the previous refresh's cost stays within MaxSpend. It never sends while a run is
// going on, and a real request moves the schedule. Register it last, after Breakpoints, so the
// request it repeats carries the same cache hints.
type Warmer struct {
	// MaxSpend is the most, in US dollars, one agent's refreshes may cost. Zero (the default)
	// turns warming off.
	MaxSpend float64
	// TTL is the cache's lifetime (DefaultTTL when zero; time.Hour for "1h" hints).
	TTL time.Duration
	// Lead is how long before expiry a refresh is sent (DefaultLead when zero).
	Lead time.Duration
	// Now, AfterFunc and Open default to time.Now, time.AfterFunc and contract.OpenProvider;
	// tests replace them.
	Now       func() time.Time
	AfterFunc func(d time.Duration, f func()) (stop func() bool)
	Open      func(provider, model string) (contract.Provider, error)

	mu      sync.Mutex
	current *warmState
}

var _ contract.Extension = (*Warmer)(nil)

// Name implements contract.Extension.
func (*Warmer) Name() string { return "cache-warm" }

// Setup implements contract.Extension. Each agent gets its own schedule and spend; the latest
// agent is the one Active refers to.
func (w *Warmer) Setup(api contract.ExtensionAPI) error {
	st := w.newState(api.AppendEntry)
	api.TransformContext(func(_ context.Context, req *contract.Request, info contract.TurnInfo) (*contract.Request, error) {
		st.sent(req, info)
		return req, nil // unchanged
	})
	api.OnEvent(st.event)
	api.SessionEnd(func(context.Context, *contract.SessionEndInfo) error { st.close(); return nil })
	return nil
}

// Active tells the warmer the user is doing something (typing a message), so another request is
// likely. Hosts call it; it is safe to call often and from any goroutine.
func (w *Warmer) Active() {
	w.mu.Lock()
	st := w.current
	w.mu.Unlock()
	if st != nil {
		st.active()
	}
}

func (w *Warmer) newState(appendEntry func(context.Context, string, json.RawMessage) error) *warmState {
	st := &warmState{w: w, appendEntry: appendEntry}
	w.mu.Lock()
	w.current = st
	w.mu.Unlock()
	return st
}

func (w *Warmer) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Warmer) after(d time.Duration, f func()) func() bool {
	if w.AfterFunc != nil {
		return w.AfterFunc(d, f)
	}
	return time.AfterFunc(d, f).Stop
}

func (w *Warmer) ttl() time.Duration {
	if w.TTL > 0 {
		return w.TTL
	}
	return DefaultTTL
}

func (w *Warmer) delay() time.Duration {
	lead := w.Lead
	if lead <= 0 {
		lead = DefaultLead
	}
	return max(w.ttl()-lead, time.Second)
}

// warmState is one agent's warmer.
type warmState struct {
	w           *Warmer
	appendEntry func(context.Context, string, json.RawMessage) error

	mu         sync.Mutex
	req        *contract.Request
	model      contract.ModelInfo
	gen        int // bumped by every real request and by close
	running    bool
	closed     bool
	lastActive time.Time
	spent      float64
	lastCost   float64
	stop       func() bool
}

// warmRecord is a WarmEntry's data.
type warmRecord struct {
	Provider string         `json:"provider"`
	Model    string         `json:"model"`
	Usage    contract.Usage `json:"usage"`
}

func (s *warmState) sent(req *contract.Request, info contract.TurnInfo) {
	if s.w.MaxSpend <= 0 {
		return
	}
	clone, err := req.Clone()
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.req, s.model = clone, info.Model
	s.lastActive = s.w.now()
	s.scheduleLocked()
}

func (s *warmState) event(e contract.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch e.(type) {
	case *contract.AgentStart:
		s.running = true
	case *contract.AgentEnd:
		s.running = false
		s.lastActive = s.w.now()
	}
}

func (s *warmState) active() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastActive = s.w.now()
}

func (s *warmState) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.stop != nil {
		s.stop()
	}
}

func (s *warmState) spentUSD() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spent
}

// scheduleLocked replaces the pending refresh with one shortly before the cache expires.
func (s *warmState) scheduleLocked() {
	s.gen++
	gen := s.gen
	if s.stop != nil {
		s.stop()
	}
	s.stop = s.w.after(s.w.delay(), func() { s.refresh(gen) })
}

// refresh sends the last request again, if it is still the last and the next request is likely.
func (s *warmState) refresh(gen int) {
	s.mu.Lock()
	if gen != s.gen || s.closed || s.running || s.req == nil {
		s.mu.Unlock()
		return
	}
	idle := s.w.now().Sub(s.lastActive)
	if idle >= s.w.ttl() || s.spent+s.lastCost > s.w.MaxSpend {
		s.stop = nil
		s.mu.Unlock()
		return
	}
	req, model := *s.req, s.model
	s.mu.Unlock()

	req.MaxOutputTokens = 1
	usage, err := s.send(&req, model)
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.gen || s.closed {
		return
	}
	if err == nil {
		// The provider's cost when it reports one, else the model's price list (recorded too, as
		// the agent does for messages); a model with neither, such as a local one, costs nothing.
		cost := 0.0
		switch {
		case usage.Cost != nil:
			cost = usage.Cost.Total
		case model.Pricing != nil:
			c := model.Pricing.Cost(usage)
			usage.Cost = &c
			cost = c.Total
		}
		s.spent += cost
		s.lastCost = cost
		data, _ := json.Marshal(warmRecord{Provider: model.Provider, Model: model.ID, Usage: usage})
		_ = s.appendEntry(context.Background(), WarmEntry, data)
	}
	s.scheduleLocked()
}

// send streams the request and returns its usage.
func (s *warmState) send(req *contract.Request, model contract.ModelInfo) (contract.Usage, error) {
	open := s.w.Open
	if open == nil {
		open = contract.OpenProvider
	}
	p, err := open(model.Provider, model.ID)
	if err != nil {
		return contract.Usage{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var usage contract.Usage
	for ev := range p.Stream(ctx, req) {
		switch e := ev.(type) {
		case *contract.StreamUsage:
			usage = e.Usage.Apply(usage)
		case *contract.StreamError:
			err = fmt.Errorf("cache warm: %s", e.Error.Message)
		}
	}
	return usage, err
}
