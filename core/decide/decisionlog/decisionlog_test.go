package decisionlog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/session"
)

var bg = context.Background()

func sampleRecord() *decisionlog.Record {
	return &decisionlog.Record{
		Hook: "permission", Acted: true, Action: "ask", Reason: "external, asked; p=0.71", LatencyMs: 412,
		Subject: decisionlog.Subject{Turn: 3, RunID: "run-1", ToolCallID: "call_9"},
		Classification: &contract.ClassifyResult{
			API: "tiered", Provider: "typesafe", Model: "jev-latest", StopReason: contract.ClassifierStop, Timestamp: 1000,
			Answers: contract.Answers{
				"tier": &contract.ChoiceAnswer{Choice: "external", Probabilities: map[string]float64{"external": 0.71, "exec": 0.29}, Confidence: 0.71},
				"ok":   &contract.BoolAnswer{Probability: 0.9},
			},
			Sources: map[string]contract.AnswerSource{"tier": {Tier: 1, API: "chat", Provider: "ollama", Model: "qwen3.5", Uncalibrated: true}},
			Usage:   &contract.Usage{InputTokens: 300, OutputTokens: 20, TotalTokens: 320},
		},
	}
}

func TestRoundTripThroughASession(t *testing.T) {
	home := t.TempDir()
	store := session.NewJSONL(home, session.Options{})
	s, err := store.Create(bg, contract.CreateOptions{CWD: "/work"})
	if err != nil {
		t.Fatal(err)
	}
	// A conversation entry first: decisions sit among ordinary entries.
	if _, err := s.Append(bg, &contract.MessageEntry{Message: &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "hi"}}}}); err != nil {
		t.Fatal(err)
	}
	log := decisionlog.New(s)
	rec := sampleRecord()
	id, err := log.Record(bg, rec)
	if err != nil || !strings.HasPrefix(id, "d-") {
		t.Fatalf("%q %v", id, err)
	}
	if rec.ID != "" {
		t.Error("Record modified its argument")
	}
	id2, err := log.Record(bg, &decisionlog.Record{ID: "mine", Hook: "route", Action: "route:mid", Subject: decisionlog.Subject{ModelChangeID: "e7"}})
	if err != nil || id2 != "mine" {
		t.Fatalf("%q %v", id2, err)
	}
	if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeUserOverrode, Detail: "approved"}); err != nil {
		t.Fatal(err)
	}
	if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeToolFailed}); err != nil {
		t.Fatal(err)
	}
	if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: "gone", Kind: decisionlog.OutcomeToolOK}); err != nil {
		t.Fatal(err)
	}

	// The entries are custom entries pi ignores.
	for _, e := range s.Entries()[1:] {
		c, ok := e.(*contract.CustomEntry)
		if !ok || (c.CustomType != decisionlog.CustomType && c.CustomType != decisionlog.OutcomeCustomType) {
			t.Errorf("entry %T %+v", e, e)
		}
	}
	if got := s.Entries()[1].(*contract.CustomEntry).CustomType; got != "larp.decision" {
		t.Errorf("customType %q", got)
	}

	// Reopen from disk: the records survive and the outcomes find their decision.
	reopened, err := store.Open(bg, s.Header().ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decisionlog.Read(reopened.Entries())
	if err != nil || len(got) != 2 {
		t.Fatalf("%d decisions: %v", len(got), err)
	}
	want := *sampleRecord()
	want.ID = id
	if diff := cmp.Diff(want, got[0].Record); diff != "" {
		t.Errorf("record (-want +got):\n%s", diff)
	}
	if got[0].EntryID == "" || got[0].Timestamp == 0 {
		t.Errorf("entry link %+v", got[0])
	}
	if len(got[0].Outcomes) != 2 || got[0].Outcomes[0].Kind != decisionlog.OutcomeUserOverrode || got[0].Outcomes[0].Detail != "approved" ||
		got[0].Outcomes[1].Kind != decisionlog.OutcomeToolFailed {
		t.Errorf("outcomes %+v", got[0].Outcomes)
	}
	if got[1].ID != "mine" || got[1].Subject.ModelChangeID != "e7" || got[1].Classification != nil || len(got[1].Outcomes) != 0 {
		t.Errorf("second %+v", got[1])
	}
	// The decision records do not enter the model's context.
	msgs, _, err := reopened.BuildContext()
	if err != nil || len(msgs) != 1 {
		t.Errorf("context %d messages: %v", len(msgs), err)
	}
}

func TestWriteJSONL(t *testing.T) {
	s, err := session.NewMemory(session.Options{}).Create(bg, contract.CreateOptions{CWD: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	log := decisionlog.New(s)
	id, _ := log.Record(bg, sampleRecord())
	_, _ = log.Record(bg, &decisionlog.Record{Hook: "route", Action: "keep"})
	_ = log.Outcome(bg, decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeToolOK})
	ds, err := decisionlog.Read(s.Entries())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := decisionlog.WriteJSONL(&buf, ds); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines:\n%s", len(lines), buf.String())
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	// Flat: the record's fields next to the entry's and the outcomes.
	for _, k := range []string{"entryId", "timestamp", "id", "hook", "acted", "action", "reason", "subject", "classification", "latencyMs", "outcomes"} {
		if _, ok := first[k]; !ok {
			t.Errorf("line lacks %q: %s", k, lines[0])
		}
	}
	if first["hook"] != "permission" || first["id"] != id {
		t.Errorf("%v", first)
	}
	if strings.Contains(lines[1], `"outcomes"`) {
		t.Errorf("empty outcomes written: %s", lines[1])
	}
	if err := decisionlog.WriteJSONL(failWriter{}, ds); err == nil {
		t.Error("write error ignored")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestReadSkipsBadEntries(t *testing.T) {
	s, err := session.NewMemory(session.Options{}).Create(bg, contract.CreateOptions{CWD: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(customType, data string) {
		t.Helper()
		if _, err := s.Append(bg, &contract.CustomEntry{CustomType: customType, Data: json.RawMessage(data)}); err != nil {
			t.Fatal(err)
		}
	}
	good, _ := decisionlog.New(s).Record(bg, &decisionlog.Record{Hook: "route", Action: "keep"})
	add(decisionlog.CustomType, `"not an object"`)
	add(decisionlog.CustomType, `{"hook":"route"}`) // no ID
	add(decisionlog.OutcomeCustomType, `{"kind":"x"}`)
	add("someone.else", `{"id":"x","hook":"y"}`)
	_, _ = s.Append(bg, &contract.LabelEntry{Label: "l"})
	got, err := decisionlog.Read(s.Entries())
	if len(got) != 1 || got[0].ID != good {
		t.Errorf("decisions %+v", got)
	}
	if err == nil || strings.Count(err.Error(), "decision log: entry") != 3 {
		t.Errorf("error %v", err)
	}
	if ds, err := decisionlog.Read(nil); ds != nil || err != nil {
		t.Errorf("empty: %v %v", ds, err)
	}
}

type failAppender struct{}

func (failAppender) Append(context.Context, contract.SessionEntry) (contract.SessionEntry, error) {
	return nil, errors.New("read-only")
}

func TestLogErrors(t *testing.T) {
	log := decisionlog.New(failAppender{})
	if _, err := log.Record(bg, &decisionlog.Record{Hook: "route"}); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("append failure: %v", err)
	}
	if _, err := log.Record(bg, &decisionlog.Record{}); err == nil {
		t.Error("record without a hook accepted")
	}
	if err := log.Outcome(bg, decisionlog.Outcome{Kind: "x"}); err == nil {
		t.Error("outcome without a decision accepted")
	}
	if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: "d"}); err == nil {
		t.Error("outcome without a kind accepted")
	}
	if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: "d", Kind: "k"}); err == nil {
		t.Error("append failure ignored")
	}
	// A record that cannot be encoded.
	bad := &decisionlog.Record{Hook: "h", Classification: &contract.ClassifyResult{Answers: contract.Answers{"q": &contract.BoolAnswer{Probability: nan()}}}}
	if _, err := decisionlog.New(failAppender{}).Record(bg, bad); err == nil || strings.Contains(err.Error(), "read-only") {
		t.Errorf("encode failure: %v", err)
	}
}

func nan() float64 {
	zero := 0.0
	return zero / zero
}

func TestConcurrentLogging(t *testing.T) {
	s, err := session.NewMemory(session.Options{}).Create(bg, contract.CreateOptions{CWD: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	log := decisionlog.New(s)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := log.Record(bg, &decisionlog.Record{Hook: "route", Action: "keep"})
			if err != nil {
				t.Error(err)
				return
			}
			if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeTurnPassed}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	ds, err := decisionlog.Read(s.Entries())
	if err != nil || len(ds) != 20 {
		t.Fatalf("%d decisions: %v", len(ds), err)
	}
	for _, d := range ds {
		if len(d.Outcomes) != 1 {
			t.Errorf("%s has %d outcomes", d.ID, len(d.Outcomes))
		}
	}
}

func TestTopProbability(t *testing.T) {
	if got := decisionlog.TopProbability(nil); got != 0 {
		t.Errorf("nil classification: %v", got)
	}
	if got := decisionlog.TopProbability(&contract.ClassifyResult{}); got != 0 {
		t.Errorf("no answers: %v", got)
	}
	choice := &contract.ChoiceAnswer{Choice: "exec", Probabilities: map[string]float64{"exec": 0.6, "read": 0.4}}
	got := decisionlog.TopProbability(&contract.ClassifyResult{Answers: contract.Answers{"tier": choice}})
	if got != 0.6 {
		t.Errorf("choice: the chosen option's probability, got %v", got)
	}
	// The highest of several answers wins: a bool contributes max(p, 1-p), a score its confidence.
	res := &contract.ClassifyResult{Answers: contract.Answers{
		"tier": choice,
		"ok":   &contract.BoolAnswer{Probability: 0.05},
		"s":    &contract.ScoreAnswer{Score: 0.5, Confidence: 0.3},
	}}
	if got := decisionlog.TopProbability(res); got != 0.95 {
		t.Errorf("top of several answers: %v", got)
	}
}

func TestWithEventsReportsEveryDecision(t *testing.T) {
	var got []*contract.DecisionMade
	log := decisionlog.New(&memAppender{}, decisionlog.WithEvents(func(d *contract.DecisionMade) { got = append(got, d) }))

	// Probability the hook gave is used as is; with none, the classification's top answer is.
	if _, err := log.Record(bg, &decisionlog.Record{ID: "a", Hook: "route", Action: "route:mid", Probability: 0.4}); err != nil {
		t.Fatal(err)
	}
	rec := sampleRecord()
	rec.ID = "b"
	if _, err := log.Record(bg, rec); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "a" || got[0].Probability != 0.4 || got[1].ID != "b" || got[1].Probability != 0.9 {
		t.Fatalf("events: %+v", got)
	}
	if !got[1].Acted || got[1].Hook != "permission" || got[1].Action != "ask" || got[1].Reason == "" {
		t.Errorf("event fields: %+v", got[1])
	}

	// A failed write is still reported to the UI, and the error still comes back.
	got = nil
	failing := decisionlog.New(failAppender{}, decisionlog.WithEvents(func(d *contract.DecisionMade) { got = append(got, d) }))
	if _, err := failing.Record(bg, &decisionlog.Record{ID: "c", Hook: "route", Action: "x"}); err == nil {
		t.Error("append failure ignored")
	}
	if len(got) != 1 || got[0].ID != "c" {
		t.Errorf("event after a failed write: %+v", got)
	}
	// A record with no hook is refused before anything is written or reported.
	got = nil
	if _, err := log.Record(bg, &decisionlog.Record{}); err == nil || len(got) != 0 {
		t.Errorf("hookless record: err=%v events=%d", err, len(got))
	}
}

func TestRecordAssignsDistinctIDs(t *testing.T) {
	log := decisionlog.New(&memAppender{})
	a, err1 := log.Record(bg, &decisionlog.Record{Hook: "route"})
	b, err2 := log.Record(bg, &decisionlog.Record{Hook: "route"})
	if err1 != nil || err2 != nil || a == b || !strings.HasPrefix(a, "d-") || !strings.HasPrefix(b, "d-") {
		t.Errorf("%q %q %v %v", a, b, err1, err2)
	}
}

type memAppender struct{ entries []contract.SessionEntry }

func (m *memAppender) Append(_ context.Context, e contract.SessionEntry) (contract.SessionEntry, error) {
	m.entries = append(m.entries, e)
	return e, nil
}
