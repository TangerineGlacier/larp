package cache_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// recorder answers warm requests and keeps them.
type recorder struct {
	mu   sync.Mutex
	reqs []*contract.Request
}

func (r *recorder) Info() contract.ModelInfo {
	return contract.ModelInfo{Provider: "anthropic", ID: "claude-test"}
}

func (r *recorder) Stream(_ context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	r.mu.Lock()
	r.reqs = append(r.reqs, req)
	r.mu.Unlock()
	ch := make(chan contract.ProviderEvent, 1)
	ch <- &contract.StreamDone{StopReason: contract.StopEndTurn}
	close(ch)
	return ch
}

// In an agent: the warmer repeats the request that was sent, with the breakpoints' hints (it is
// registered after them), and its hook reports no failure.
func TestWarmerInAnAgent(t *testing.T) {
	var (
		mu    sync.Mutex
		fire  func()
		delay time.Duration
	)
	rec := &recorder{}
	w := &cache.Warmer{
		MaxSpend: 1,
		AfterFunc: func(d time.Duration, f func()) func() bool {
			mu.Lock()
			defer mu.Unlock()
			fire, delay = f, d
			return func() bool { return true }
		},
		Open: func(string, string) (contract.Provider, error) { return rec, nil },
	}
	m := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	a, err := agent.New(agent.Options{Provider: m, Extensions: []contract.Extension{&cache.Breakpoints{Messages: true}, w}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	var errs []string
	a.Subscribe(func(e contract.Event) {
		if ev, ok := e.(*contract.ErrorEvent); ok {
			errs = append(errs, ev.Message)
		}
	})
	r, err := a.PromptText(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	w.Active()
	if len(errs) > 0 {
		t.Fatalf("errors: %q", errs)
	}
	mu.Lock()
	f, d := fire, delay
	mu.Unlock()
	if f == nil || d != cache.DefaultTTL-cache.DefaultLead {
		t.Fatalf("scheduled %v after %s", f != nil, d)
	}
	f()
	if len(rec.reqs) != 1 || rec.reqs[0].MaxOutputTokens != 1 {
		t.Fatalf("warm requests %d", len(rec.reqs))
	}
	msgs := rec.reqs[0].Messages
	last := msgs[len(msgs)-1].(*contract.UserMessage)
	if last.Content.Text() != "hello" || last.Content[len(last.Content)-1].(*contract.TextBlock).Cache == nil {
		t.Errorf("the warm request is not the hinted one: %+v", last.Content)
	}
}
