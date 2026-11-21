package larptest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// MockClassifier is a contract.Classifier that answers from a script, for testing everything
// that asks classifier questions. It is safe for concurrent use.
//
// Script answers by question ID with Choice, Score, Bool or Answer. A request with a question
// that has no scripted answer fails, as a backend that cannot answer would. Every request is
// recorded.
type MockClassifier struct {
	mu       sync.Mutex
	answers  map[string]func(contract.Question) (contract.Answer, error)
	latency  time.Duration
	err      error
	failures int // the first failures calls fail with failErr
	failErr  error
	api      string
	provider string
	model    string
	uncal    bool
	usage    *contract.Usage
	calls    int
	requests []*contract.ClassifyRequest
}

var _ contract.Classifier = (*MockClassifier)(nil)

// NewMockClassifier returns a classifier with no scripted answers that identifies as API
// "mock", provider "mock" and model "mock".
func NewMockClassifier() *MockClassifier {
	return &MockClassifier{
		answers: map[string]func(contract.Question) (contract.Answer, error){},
		api:     "mock", provider: "mock", model: "mock",
	}
}

// Answer scripts a fixed answer for a question. The answer must match the question's type
// when asked, or the request fails.
func (m *MockClassifier) Answer(question string, a contract.Answer) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers[question] = func(contract.Question) (contract.Answer, error) { return a, nil }
	return m
}

// Choice scripts a choice answer. The probabilities are built when the question is asked:
// the chosen option gets confidence and the other options share the rest.
func (m *MockClassifier) Choice(question, choice string, confidence float64) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers[question] = func(q contract.Question) (contract.Answer, error) {
		cq, ok := q.(*contract.ChoiceQuestion)
		if !ok {
			return nil, fmt.Errorf("question %q is a %s question, scripted as choice", question, q.QuestionType())
		}
		probs := make(map[string]float64, len(cq.Criteria))
		for opt := range cq.Criteria {
			if opt == choice {
				probs[opt] = confidence
			} else {
				probs[opt] = (1 - confidence) / float64(len(cq.Criteria)-1)
			}
		}
		return &contract.ChoiceAnswer{Choice: choice, Probabilities: probs, Confidence: confidence}, nil
	}
	return m
}

// Score scripts a score answer.
func (m *MockClassifier) Score(question string, score, confidence float64) *MockClassifier {
	return m.Answer(question, &contract.ScoreAnswer{Score: score, Confidence: confidence})
}

// Bool scripts a bool answer with the probability that it is true.
func (m *MockClassifier) Bool(question string, probability float64) *MockClassifier {
	return m.Answer(question, &contract.BoolAnswer{Probability: probability})
}

// WithLatency makes every call wait d before answering. Cancelling the context ends the wait.
func (m *MockClassifier) WithLatency(d time.Duration) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.latency = d
	return m
}

// WithError makes every call fail with err.
func (m *MockClassifier) WithError(err error) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
	return m
}

// FailFirst makes the first n calls fail with err, and later calls answer.
func (m *MockClassifier) FailFirst(n int, err error) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures, m.failErr = n, err
	return m
}

// Identify sets the API, provider and model the results name.
func (m *MockClassifier) Identify(api, provider, model string) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.api, m.provider, m.model = api, provider, model
	return m
}

// Uncalibrated marks the results' probabilities as uncalibrated, as the chat-model fallback
// does.
func (m *MockClassifier) Uncalibrated(v bool) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.uncal = v
	return m
}

// WithUsage makes every result report a copy of u as its usage.
func (m *MockClassifier) WithUsage(u *contract.Usage) *MockClassifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usage = u
	return m
}

// Calls returns the number of Classify calls so far.
func (m *MockClassifier) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// Requests returns every request received, in order.
func (m *MockClassifier) Requests() []*contract.ClassifyRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*contract.ClassifyRequest(nil), m.requests...)
}

// Classify implements contract.Classifier.
func (m *MockClassifier) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	m.mu.Lock()
	m.calls++
	call := m.calls
	m.requests = append(m.requests, req)
	latency, fixedErr, failures, failErr := m.latency, m.err, m.failures, m.failErr
	api, provider, model, uncal := m.api, m.provider, m.model, m.uncal
	var usage *contract.Usage
	if m.usage != nil {
		u := *m.usage
		usage = &u
	}
	script := make(map[string]func(contract.Question) (contract.Answer, error), len(m.answers))
	for id, fn := range m.answers {
		script[id] = fn
	}
	m.mu.Unlock()

	start := time.Now()
	if latency > 0 {
		t := time.NewTimer(latency)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return nil, fmt.Errorf("mock classifier: %w", ctx.Err())
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("mock classifier: %w", err)
	}
	if fixedErr != nil {
		return nil, fixedErr
	}
	if call <= failures {
		return nil, failErr
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	answers := make(contract.Answers, len(req.Questions))
	for id, q := range req.Questions {
		fn, ok := script[id]
		if !ok {
			return nil, fmt.Errorf("mock classifier: no scripted answer for question %q", id)
		}
		a, err := fn(q)
		if err != nil {
			return nil, fmt.Errorf("mock classifier: %w", err)
		}
		answers[id] = a
	}
	if err := req.CheckAnswers(answers); err != nil {
		return nil, fmt.Errorf("mock classifier: %w", errors.Join(errors.New("scripted answers do not fit the questions"), err))
	}
	return &contract.ClassifyResult{
		API: api, Provider: provider, Model: model, Answers: answers,
		StopReason: contract.ClassifierStop, Timestamp: start.UnixMilli(),
		DurationMs: time.Since(start).Milliseconds(), Uncalibrated: uncal, Usage: usage,
	}, nil
}
