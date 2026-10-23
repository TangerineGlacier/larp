package larptest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// Recorder is a Provider that passes every call to another provider and records the
// streamed events as a Script, so a session with a real model can be replayed later with
// LoadScript (for deterministic regression tests).
//
// Only responses are recorded. Requests (system prompt, messages, metadata) are never
// written, so API keys or other secrets passed in requests cannot end up in the file.
// Review recordings before committing them anyway: the model's replies are stored
// verbatim.
type Recorder struct {
	inner contract.Provider
	path  string

	mu     sync.Mutex
	turns  []ScriptTurn // in call order
	err    error
	writes sync.WaitGroup
}

var _ contract.Provider = (*Recorder)(nil)

// Record wraps inner and writes the recording to path after every completed stream.
func Record(inner contract.Provider, path string) *Recorder {
	return &Recorder{inner: inner, path: path}
}

// Info implements contract.Provider.
func (r *Recorder) Info() contract.ModelInfo { return r.inner.Info() }

// Stream implements contract.Provider.
func (r *Recorder) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	r.mu.Lock()
	slot := len(r.turns)
	r.turns = append(r.turns, ScriptTurn{})
	r.mu.Unlock()

	in := r.inner.Stream(ctx, req)
	out := make(chan contract.ProviderEvent)
	r.writes.Add(1)
	go func() {
		defer r.writes.Done()
		defer close(out)
		var events []json.RawMessage
		defer func() { r.finish(slot, events) }()
		if in == nil {
			return
		}
		for e := range in {
			raw, err := contract.MarshalProviderEvent(e)
			if err == nil {
				events = append(events, raw)
			}
			select {
			case out <- e:
			case <-ctx.Done():
				for range in { // let the inner provider finish
				}
				return
			}
		}
	}()
	return out
}

func (r *Recorder) finish(slot int, events []json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// A stream that produced no events (a nil channel) is recorded as an empty turn, which
	// LoadScript replays as a plain "done" turn: the closest a script can express.
	r.turns[slot] = ScriptTurn{Events: events}
	if err := r.saveLocked(); err != nil {
		r.err = err
	}
}

// saveLocked writes the script atomically. Turns still streaming are written as empty.
func (r *Recorder) saveLocked() error {
	info := r.inner.Info()
	data, err := json.MarshalIndent(Script{Model: &info, Turns: r.turns}, "", "  ")
	if err != nil {
		return fmt.Errorf("record: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), ".record-*")
	if err != nil {
		return fmt.Errorf("record: %w", err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("record: write %s: %w", r.path, firstErr(werr, cerr))
	}
	if err := os.Rename(tmp.Name(), r.path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("record: %w", err)
	}
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// Wait blocks until every stream started so far has been recorded, and returns the last
// error writing the file, if any.
func (r *Recorder) Wait() error {
	r.writes.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}
