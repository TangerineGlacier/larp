package decisionlog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Custom entry types.
const (
	// CustomType is the customType of a decision entry.
	CustomType = "larp.decision"
	// OutcomeCustomType is the customType of an outcome entry.
	OutcomeCustomType = "larp.decision.outcome"
)

// Subject links a decision to what it decided about. Set the fields that apply.
type Subject struct {
	// Turn is the turn number within the run, and RunID the run.
	Turn  int    `json:"turn,omitempty"`
	RunID string `json:"runId,omitempty"`
	// ToolCallID is the tool call a permission or error decision was about.
	ToolCallID string `json:"toolCallId,omitempty"`
	// CompactionID is the ID of the compaction entry a compaction decision produced.
	CompactionID string `json:"compactionId,omitempty"`
	// ModelChangeID is the ID of the model_change entry a routing or escalation decision wrote.
	ModelChangeID string `json:"modelChangeId,omitempty"`
}

// Record is one decision. Its JSON is the entry's data.
type Record struct {
	// ID identifies the decision, so outcomes can point at it. Log.Record fills it when empty.
	ID string `json:"id"`
	// Hook names the decision hook (policy.Hook): "permission", "route", ….
	Hook string `json:"hook"`
	// Acted says whether the decision was acted on. A hook in shadow mode decides and logs
	// but does not act, so Acted is false.
	Acted bool `json:"acted"`
	// Action is what the hook decided or would have done, in the hook's own words: "allow",
	// "ask", "block", "escalate", "route:mid", "evict", "keep", ….
	Action string `json:"action"`
	// Reason is a one-line explanation for people ("external, asked; p=0.71").
	Reason string `json:"reason,omitempty"`
	// Subject says what the decision was about.
	Subject Subject `json:"subject"`
	// Classification is what the classifier answered: backend, model, the answers with their
	// probabilities (the keys are the question IDs), usage and which tier answered each
	// question. Nil when no classifier ran (a rule settled the case, or the backend failed).
	Classification *contract.ClassifyResult `json:"classification,omitempty"`
	// Error is the classifier's failure when the hook fell back to its no-decision behaviour.
	Error string `json:"error,omitempty"`
	// LatencyMs is how long the decision took, classifier included.
	LatencyMs int64 `json:"latencyMs"`
	// Probability is the probability the decision rests on, in [0, 1], for the decision event
	// and for plots. Zero means the hook did not say: the event then carries TopProbability of
	// the classification.
	Probability float64 `json:"probability,omitempty"`
	// Detail is hook-specific data for people and for evals: the compact hook puts the plans there.
	// It must be valid JSON when set.
	Detail json.RawMessage `json:"detail,omitempty"`
}

// TopProbability is the highest probability among a classification's answers: the chosen
// option's probability for a choice, max(p, 1-p) for a bool, and the confidence for a score.
// It is 0 for no classification.
func TopProbability(c *contract.ClassifyResult) float64 {
	if c == nil {
		return 0
	}
	top := 0.0
	for _, a := range c.Answers {
		p := 0.0
		switch a := a.(type) {
		case *contract.ChoiceAnswer:
			p = a.Probabilities[a.Choice]
		default:
			p = contract.Confidence(a)
		}
		top = max(top, p)
	}
	return top
}

// Outcome kinds. A hook may use its own too.
const (
	// OutcomeToolFailed says a tool call that was allowed went on to fail.
	OutcomeToolFailed = "tool_failed"
	// OutcomeToolOK says a tool call that was allowed succeeded.
	OutcomeToolOK = "tool_ok"
	// OutcomeUserApproved says a person approved what the decision asked about.
	OutcomeUserApproved = "user_approved"
	// OutcomeUserDenied says a person refused what the decision asked about.
	OutcomeUserDenied = "user_denied"
	// OutcomeUserOverrode says a person did the opposite of what the decision chose.
	OutcomeUserOverrode = "user_overrode"
	// OutcomeTurnPassed says a turn the decision escalated or checked went on to pass.
	OutcomeTurnPassed = "turn_passed"
	// OutcomeTurnFailed says it went on to fail.
	OutcomeTurnFailed = "turn_failed"
)

// Outcome is something learned after a decision. Its JSON is an outcome entry's data.
type Outcome struct {
	// DecisionID is the Record.ID it belongs to.
	DecisionID string `json:"decisionId"`
	// Kind is one of the Outcome constants or the hook's own.
	Kind string `json:"kind"`
	// Detail is a one-line note: the tool's error, the user's words.
	Detail string `json:"detail,omitempty"`
}

// Appender is the part of contract.Session a Log writes through.
type Appender interface {
	Append(ctx context.Context, e contract.SessionEntry) (contract.SessionEntry, error)
}

// Log writes decisions and outcomes to a session. It is safe for concurrent use.
type Log struct {
	s     Appender
	newID func() string
	emit  func(*contract.DecisionMade)

	mu sync.Mutex // keeps a decision's entry and its outcomes in call order
}

// Option configures a Log.
type Option func(*Log)

// WithEvents makes the Log report every recorded decision to emit as a decision event
// (contract.DecisionMade), so UIs can show it. emit is called after the record is written,
// or after the write failed.
func WithEvents(emit func(*contract.DecisionMade)) Option { return func(l *Log) { l.emit = emit } }

// New returns a Log that writes to s.
func New(s Appender, opts ...Option) *Log {
	l := &Log{s: s, newID: randomID}
	for _, o := range opts {
		o(l)
	}
	return l
}

func randomID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "d-" + hex.EncodeToString(b[:])
}

// Record appends a decision to the session and returns its ID, which Record assigns when
// rec.ID is empty. rec itself is not modified.
func (l *Log) Record(ctx context.Context, rec *Record) (string, error) {
	r := *rec
	if r.ID == "" {
		r.ID = l.newID()
	}
	if r.Hook == "" {
		return "", errors.New("decision log: record has no hook")
	}
	err := l.append(ctx, CustomType, &r)
	if l.emit != nil {
		p := r.Probability
		if p == 0 {
			p = TopProbability(r.Classification)
		}
		l.emit(&contract.DecisionMade{
			ID: r.ID, Hook: r.Hook, Action: r.Action, Acted: r.Acted, Reason: r.Reason, Probability: p, Error: r.Error,
		})
	}
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

// Outcome appends what was learned about an earlier decision.
func (l *Log) Outcome(ctx context.Context, o Outcome) error {
	if o.DecisionID == "" || o.Kind == "" {
		return errors.New("decision log: outcome needs a decision ID and a kind")
	}
	return l.append(ctx, OutcomeCustomType, &o)
}

func (l *Log) append(ctx context.Context, customType string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("decision log: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.s.Append(ctx, &contract.CustomEntry{CustomType: customType, Data: data}); err != nil {
		return fmt.Errorf("decision log: %w", err)
	}
	return nil
}

// Decision is a record as read back from a session: the entry it lives in, when it was
// written, and the outcomes learned since.
type Decision struct {
	// EntryID and Timestamp are the session entry's.
	EntryID   string
	Timestamp contract.EntryTime
	Record
	Outcomes []Outcome
}

// decisionJSON is the exported form: the record's fields flattened, with the entry and the
// outcomes alongside.
type decisionJSON struct {
	EntryID   string             `json:"entryId"`
	Timestamp contract.EntryTime `json:"timestamp"`
	Record
	Outcomes []Outcome `json:"outcomes,omitempty"`
}

// MarshalJSON writes the decision as one flat object.
func (d Decision) MarshalJSON() ([]byte, error) {
	return json.Marshal(decisionJSON(d))
}

// Read collects the decisions in entries, in file order, with their outcomes. Entries that
// are not decisions are skipped. A decision or outcome that cannot be decoded is skipped too
// and reported in the returned error, which joins one error per bad entry; the decisions that
// did decode are returned either way. An outcome whose decision is not among the entries
// (for example a decision on a branch that was cut away) is dropped.
func Read(entries []contract.SessionEntry) ([]Decision, error) {
	var out []Decision
	byID := map[string]int{}
	var errs []error
	var outcomes []Outcome
	for _, e := range entries {
		c, ok := e.(*contract.CustomEntry)
		if !ok {
			continue
		}
		switch c.CustomType {
		case CustomType:
			var r Record
			if err := json.Unmarshal(c.Data, &r); err != nil || r.ID == "" || r.Hook == "" {
				errs = append(errs, badEntry(c, err))
				continue
			}
			byID[r.ID] = len(out)
			out = append(out, Decision{EntryID: c.ID, Timestamp: c.Timestamp, Record: r})
		case OutcomeCustomType:
			var o Outcome
			if err := json.Unmarshal(c.Data, &o); err != nil || o.DecisionID == "" || o.Kind == "" {
				errs = append(errs, badEntry(c, err))
				continue
			}
			outcomes = append(outcomes, o)
		}
	}
	for _, o := range outcomes {
		if i, ok := byID[o.DecisionID]; ok {
			out[i].Outcomes = append(out[i].Outcomes, o)
		}
	}
	return out, errors.Join(errs...)
}

func badEntry(c *contract.CustomEntry, err error) error {
	if err == nil {
		err = errors.New("missing fields")
	}
	return fmt.Errorf("decision log: entry %s (%s): %w", c.ID, c.CustomType, err)
}

// WriteJSONL writes one JSON object per decision, one per line.
func WriteJSONL(w io.Writer, decisions []Decision) error {
	enc := json.NewEncoder(w)
	for _, d := range decisions {
		if err := enc.Encode(d); err != nil {
			return err
		}
	}
	return nil
}
