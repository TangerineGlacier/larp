package classify

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func tieredRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{"x":1}`),
		Questions: contract.Questions{
			"a": &contract.ChoiceQuestion{Instructions: "?", Criteria: map[string]string{"p": "", "q": ""}},
			"b": &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "t", False: "f"}},
		},
	}
}

func mock(name string) *larptest.MockClassifier {
	return larptest.NewMockClassifier().Identify("api-"+name, "prov-"+name, "model-"+name)
}

func TestTiered(t *testing.T) {
	boom := &contract.ProviderError{Message: "boom", Code: contract.ErrOverloaded, Retryable: true}
	tests := []struct {
		name       string
		tiers      func() []*larptest.MockClassifier
		floors     []float64
		wantTiers  map[string]int // question -> tier that answered
		wantCalls  []int
		wantAsked  [][]string // questions each tier was asked
		wantTop    string     // result's Model
		wantErr    []string
		wantChoice string
	}{
		{
			name: "confident first tier answers everything",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{mock("0").Choice("a", "p", 0.95).Bool("b", 0.99), mock("1")}
			},
			floors:    []float64{0.8},
			wantTiers: map[string]int{"a": 0, "b": 0}, wantCalls: []int{1, 0}, wantAsked: [][]string{{"a", "b"}}, wantTop: "model-0",
			wantChoice: "p",
		},
		{
			name: "partial escalation sends only the low-confidence question",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{
					mock("0").Choice("a", "p", 0.5).Bool("b", 0.99),
					mock("1").Choice("a", "q", 0.9),
				}
			},
			floors:    []float64{0.8},
			wantTiers: map[string]int{"a": 1, "b": 0}, wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a"}}, wantTop: "model-1",
			wantChoice: "q",
		},
		{
			name: "bool confidence is max(p, 1-p)",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{
					mock("0").Choice("a", "p", 0.9).Bool("b", 0.1), // confident "no": 0.9
					mock("1"),
				}
			},
			floors:    []float64{0.85},
			wantTiers: map[string]int{"a": 0, "b": 0}, wantCalls: []int{1, 0}, wantAsked: [][]string{{"a", "b"}}, wantTop: "model-0",
			wantChoice: "p",
		},
		{
			name: "everything escalates through three tiers",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{
					mock("0").Choice("a", "p", 0.5).Bool("b", 0.5),
					mock("1").Choice("a", "p", 0.6).Bool("b", 0.95),
					mock("2").Choice("a", "q", 0.7),
				}
			},
			floors:    []float64{0.9, 0.9},
			wantTiers: map[string]int{"a": 2, "b": 1}, wantCalls: []int{1, 1, 1}, wantAsked: [][]string{{"a", "b"}, {"a", "b"}, {"a"}}, wantTop: "model-2",
			wantChoice: "q",
		},
		{
			name: "the last tier's answer is kept whatever its confidence",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{mock("0").Choice("a", "p", 0.1).Bool("b", 0.5), mock("1").Choice("a", "q", 0.2).Bool("b", 0.5)}
			},
			floors:    []float64{0.9, 0.99}, // a floor for the last tier is ignored
			wantTiers: map[string]int{"a": 1, "b": 1}, wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a", "b"}}, wantTop: "model-1",
			wantChoice: "q",
		},
		{
			name: "a failing tier is skipped",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{mock("0").WithError(boom), mock("1").Choice("a", "q", 0.7).Bool("b", 0.7)}
			},
			floors:    []float64{0.9},
			wantTiers: map[string]int{"a": 1, "b": 1}, wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a", "b"}}, wantTop: "model-1",
			wantChoice: "q",
		},
		{
			name: "a failing later tier keeps the best answer so far",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{mock("0").Choice("a", "p", 0.4).Bool("b", 0.99), mock("1").WithError(boom)}
			},
			floors:    []float64{0.8},
			wantTiers: map[string]int{"a": 0, "b": 0}, wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a"}}, wantTop: "model-0",
			wantChoice: "p",
		},
		{
			name: "every tier failing names each tier and why",
			tiers: func() []*larptest.MockClassifier {
				return []*larptest.MockClassifier{mock("0").WithError(boom), mock("1").WithError(errors.New("no route"))}
			},
			floors:    []float64{0.9},
			wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a", "b"}},
			wantErr: []string{"tier 0: boom (overloaded)", "tier 1: no route", "a, b"},
		},
		{
			name: "a tier that skips a question is a failure",
			tiers: func() []*larptest.MockClassifier {
				// The mock answers only what it was asked, so script an answer of the wrong type.
				return []*larptest.MockClassifier{mock("0").Answer("a", &contract.BoolAnswer{Probability: 1}).Bool("b", 1), mock("1").Choice("a", "q", 0.7).Bool("b", 0.9)}
			},
			floors:    []float64{0.5},
			wantTiers: map[string]int{"a": 1, "b": 1}, wantCalls: []int{1, 1}, wantAsked: [][]string{{"a", "b"}, {"a", "b"}}, wantTop: "model-1",
			wantChoice: "q",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mocks := tc.tiers()
			tiers := make([]contract.Classifier, len(mocks))
			for i, m := range mocks {
				tiers[i] = m
			}
			res, err := (&Tiered{Tiers: tiers, Floors: tc.floors}).Classify(context.Background(), tieredRequest())
			for i, m := range mocks {
				if m.Calls() != tc.wantCalls[i] {
					t.Errorf("tier %d: %d calls, want %d", i, m.Calls(), tc.wantCalls[i])
				}
			}
			for i, want := range tc.wantAsked {
				var got []string
				for id := range mocks[i].Requests()[0].Questions {
					got = append(got, id)
				}
				if len(got) != len(want) {
					t.Errorf("tier %d asked %v, want %v", i, got, want)
				}
			}
			if tc.wantErr != nil {
				var te *TiersError
				if res != nil || !errors.As(err, &te) {
					t.Fatalf("%+v %v", res, err)
				}
				for _, want := range tc.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q lacks %q", err, want)
					}
				}
				var pe *contract.ProviderError
				if !errors.As(err, &pe) || pe.Message != "boom" {
					t.Errorf("errors.As reaches the tier's error: %v", pe)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := tieredRequest().CheckAnswers(res.Answers); err != nil {
				t.Error(err)
			}
			for id, tier := range tc.wantTiers {
				src, ok := res.Sources[id]
				if !ok || src.Tier != tier || src.Model != "model-"+string(rune('0'+tier)) || src.API != "api-"+string(rune('0'+tier)) {
					t.Errorf("source of %s: %+v, want tier %d", id, src, tier)
				}
			}
			if res.API != TieredAPI || res.Model != tc.wantTop || res.StopReason != contract.ClassifierStop {
				t.Errorf("result %q %q %q", res.API, res.Provider, res.Model)
			}
			if c := res.Answers["a"].(*contract.ChoiceAnswer); c.Choice != tc.wantChoice {
				t.Errorf("choice %q", c.Choice)
			}
		})
	}
}

func TestTieredUsageAndCalibration(t *testing.T) {
	u0 := &contract.Usage{InputTokens: 10, OutputTokens: 1, TotalTokens: 11}
	t0 := &fixedClassifier{res: &contract.ClassifyResult{
		API: "sys", Provider: "s", Model: "m0", StopReason: contract.ClassifierStop, Usage: u0,
		Answers: contract.Answers{
			"a": &contract.ChoiceAnswer{Choice: "p", Probabilities: map[string]float64{"p": 0.5, "q": 0.5}, Confidence: 0.5},
			"b": &contract.BoolAnswer{Probability: 0.99},
		},
	}}
	t1 := &fixedClassifier{res: &contract.ClassifyResult{
		API: "chat", Provider: "o", Model: "m1", StopReason: contract.ClassifierStop, Uncalibrated: true,
		Usage: &contract.Usage{InputTokens: 100, OutputTokens: 5, TotalTokens: 105},
		Answers: contract.Answers{
			"a": &contract.ChoiceAnswer{Choice: "q", Probabilities: map[string]float64{"p": 0.2, "q": 0.8}, Confidence: 0.8},
		},
	}}
	res, err := (&Tiered{Tiers: []contract.Classifier{t0, t1}, Floors: []float64{0.9}}).Classify(context.Background(), tieredRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Calibrated("b") || res.Calibrated("a") {
		t.Errorf("calibration: b %v, a %v", res.Calibrated("b"), res.Calibrated("a"))
	}
	if u := res.Usage; u == nil || u.InputTokens != 110 || u.OutputTokens != 6 || u.TotalTokens != 116 {
		t.Errorf("usage %+v", u)
	}
	if res.Provider != "o" || res.Model != "m1" || res.Uncalibrated {
		t.Errorf("top-level %+v", res)
	}
}

type fixedClassifier struct{ res *contract.ClassifyResult }

func (f *fixedClassifier) Classify(context.Context, *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	cp := *f.res
	cp.Answers = contract.Answers{}
	for k, v := range f.res.Answers {
		cp.Answers[k] = v
	}
	return &cp, nil
}

func TestTieredCancellation(t *testing.T) {
	larptest.CheckNoLeaks(t)
	slow := mock("0").WithLatency(5*time.Second).Choice("a", "p", 0.9).Bool("b", 0.9)
	next := mock("1").Choice("a", "p", 0.9).Bool("b", 0.9)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := (&Tiered{Tiers: []contract.Classifier{slow, next}, Floors: []float64{0.5}}).Classify(ctx, tieredRequest())
	if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	if next.Calls() != 0 {
		t.Error("the next tier was asked after cancellation")
	}
	var te *TiersError
	if errors.As(err, &te) {
		t.Error("cancellation reported as a tier failure")
	}
}

func TestTieredValidate(t *testing.T) {
	ok := mock("0")
	for name, tiered := range map[string]*Tiered{
		"no tiers":                 {},
		"nil tier":                 {Tiers: []contract.Classifier{nil}},
		"too many":                 {Tiers: []contract.Classifier{ok}, Floors: []float64{0.5, 0.5}},
		"floor too big":            {Tiers: []contract.Classifier{ok, ok}, Floors: []float64{1.5}},
		"floor negative":           {Tiers: []contract.Classifier{ok, ok}, Floors: []float64{-0.1}},
		"question floors too many": {Tiers: []contract.Classifier{ok}, QuestionFloors: map[string][]float64{"a": {0.5, 0.5}}},
		"question floor too big":   {Tiers: []contract.Classifier{ok, ok}, QuestionFloors: map[string][]float64{"a": {1.5}}},
	} {
		if _, err := tiered.Classify(context.Background(), tieredRequest()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	_, err := (&Tiered{Tiers: []contract.Classifier{ok}}).Classify(context.Background(), &contract.ClassifyRequest{})
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrInvalidRequest {
		t.Errorf("invalid request: %v", err)
	}
	// One floor fewer than tiers, or none at all, is fine.
	if _, err := (&Tiered{Tiers: []contract.Classifier{ok.Choice("a", "p", 1).Bool("b", 1)}}).Classify(context.Background(), tieredRequest()); err != nil {
		t.Error(err)
	}
}

func TestTiersErrorWithNoFailures(t *testing.T) {
	e := &TiersError{Unanswered: []string{"a"}}
	if !strings.Contains(e.Error(), "a") || len(e.Unwrap()) != 0 {
		t.Error(e)
	}
}

func TestWithTimeout(t *testing.T) {
	larptest.CheckNoLeaks(t)
	slow := mock("0").WithLatency(5*time.Second).Choice("a", "p", 1).Bool("b", 1)
	_, err := WithTimeout(slow, 30*time.Millisecond).Classify(context.Background(), tieredRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable || !strings.Contains(pe.Message, "timed out") {
		t.Errorf("error %v", err)
	}
	// The caller's own cancellation is not a timeout.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := WithTimeout(slow, time.Minute).Classify(ctx, tieredRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	// Fast calls pass through; zero returns the classifier itself.
	fast := mock("1").Choice("a", "p", 1).Bool("b", 1)
	if res, err := WithTimeout(fast, time.Minute).Classify(context.Background(), tieredRequest()); err != nil || res.Model != "model-1" {
		t.Errorf("%+v %v", res, err)
	}
	if WithTimeout(fast, 0) != contract.Classifier(fast) {
		t.Error("zero timeout wraps")
	}
}

// A question with floors of its own escalates at its own level; the others use Floors.
func TestTieredQuestionFloors(t *testing.T) {
	first := mock("0").Choice("a", "p", 0.7).Bool("b", 0.9) // b's confidence is 0.9
	second := mock("1").Choice("a", "q", 0.99).Bool("b", 0.99)
	tiered := &Tiered{
		Tiers:          []contract.Classifier{first, second},
		Floors:         []float64{0.95},                  // would send both questions on
		QuestionFloors: map[string][]float64{"a": {0.6}}, // a is kept at 0.7
	}
	res, err := tiered.Classify(context.Background(), tieredRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Sources["a"].Tier != 0 || res.Sources["b"].Tier != 1 {
		t.Errorf("sources %+v", res.Sources)
	}
	if reqs := second.Requests(); len(reqs) != 1 || len(reqs[0].Questions) != 1 || reqs[0].Questions["b"] == nil {
		t.Errorf("the second tier was asked %+v", reqs)
	}
}

func TestSumUsage(t *testing.T) {
	a := &contract.Usage{InputTokens: 1, TotalTokens: 1}
	if SumUsage(nil, nil) != nil {
		t.Error("nil + nil")
	}
	if got := SumUsage(nil, a); got == a || got.TotalTokens != 1 {
		t.Errorf("nil + a = %+v", got)
	}
	if got := SumUsage(a, a); got.TotalTokens != 2 || a.TotalTokens != 1 {
		t.Errorf("a + a = %+v, a = %+v", got, a)
	}
}
