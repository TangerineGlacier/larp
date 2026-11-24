package larptest

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func classifierRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{"k":"v"}`),
		Questions: contract.Questions{
			"c": &contract.ChoiceQuestion{Instructions: "?", Criteria: map[string]string{"a": "", "b": "", "c": ""}},
			"s": &contract.ScoreQuestion{Instructions: "?", Criteria: []string{"lo", "hi"}},
			"b": &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "t", False: "f"}},
		},
	}
}

func TestMockClassifierAnswers(t *testing.T) {
	m := NewMockClassifier().Choice("c", "b", 0.7).Score("s", 1, 0.9).Bool("b", 0.2).
		Identify("api", "prov", "mod").Uncalibrated(true)
	req := classifierRequest()
	res, err := m.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := req.CheckAnswers(res.Answers); err != nil {
		t.Fatal(err)
	}
	c := res.Answers["c"].(*contract.ChoiceAnswer)
	if c.Choice != "b" || c.Confidence != 0.7 || math.Abs(c.Probabilities["a"]-0.15) > 1e-9 || c.Probabilities["b"] != 0.7 {
		t.Errorf("%+v", c)
	}
	if res.API != "api" || res.Provider != "prov" || res.Model != "mod" || !res.Uncalibrated || res.StopReason != contract.ClassifierStop {
		t.Errorf("%+v", res)
	}
	if m.Calls() != 1 || len(m.Requests()) != 1 || m.Requests()[0] != req {
		t.Error("request not recorded")
	}
	if res.Usage != nil {
		t.Errorf("usage %+v without WithUsage", res.Usage)
	}

	// WithUsage reports a copy, so a caller that changes it does not change later results.
	u := &contract.Usage{InputTokens: 7, TotalTokens: 7}
	m.WithUsage(u)
	first, err := m.Classify(context.Background(), req)
	if err != nil || first.Usage == nil || first.Usage.TotalTokens != 7 || first.Usage == u {
		t.Fatalf("%+v %v", first, err)
	}
	first.Usage.TotalTokens = 99
	if second, _ := m.Classify(context.Background(), req); second.Usage.TotalTokens != 7 {
		t.Errorf("usage shared between results: %+v", second.Usage)
	}
}

func TestMockClassifierFailures(t *testing.T) {
	ctx := context.Background()
	req := classifierRequest()
	full := func() *MockClassifier { return NewMockClassifier().Choice("c", "a", 0.9).Score("s", 0, 1).Bool("b", 1) }

	if _, err := NewMockClassifier().Classify(ctx, req); err == nil || !strings.Contains(err.Error(), "no scripted answer") {
		t.Errorf("unscripted: %v", err)
	}
	boom := errors.New("boom")
	if _, err := full().WithError(boom).Classify(ctx, req); !errors.Is(err, boom) {
		t.Errorf("WithError: %v", err)
	}
	m := full().FailFirst(2, boom)
	for i := range 3 {
		_, err := m.Classify(ctx, req)
		if (i < 2) != errors.Is(err, boom) || (i == 2 && err != nil) {
			t.Errorf("call %d: %v", i, err)
		}
	}
	if _, err := full().Classify(ctx, &contract.ClassifyRequest{}); err == nil {
		t.Error("invalid request accepted")
	}
	// A scripted answer that does not fit its question fails the call.
	if _, err := full().Choice("c", "zzz", 0.9).Classify(ctx, req); err == nil || !strings.Contains(err.Error(), "do not fit") {
		t.Errorf("bad choice: %v", err)
	}
	if _, err := full().Score("c", 1, 1).Classify(ctx, req); err == nil {
		t.Error("score for a choice question accepted")
	}
	if _, err := full().Choice("s", "a", 1).Classify(ctx, req); err == nil {
		t.Error("choice for a score question accepted")
	}
}

func TestMockClassifierLatencyAndCancellation(t *testing.T) {
	CheckNoLeaks(t)
	req := classifierRequest()
	m := NewMockClassifier().Choice("c", "a", 0.9).Score("s", 0, 1).Bool("b", 1).WithLatency(20 * time.Millisecond)
	start := time.Now()
	if _, err := m.Classify(context.Background(), req); err != nil || time.Since(start) < 20*time.Millisecond {
		t.Errorf("latency not applied: %v after %v", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.WithLatency(5 * time.Second)
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := m.Classify(ctx, req); !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Errorf("cancel during latency: %v", err)
	}
	m.WithLatency(0)
	if _, err := m.Classify(ctx, req); !errors.Is(err, context.Canceled) {
		t.Errorf("already cancelled: %v", err)
	}
}
