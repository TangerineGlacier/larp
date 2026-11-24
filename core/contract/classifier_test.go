package contract

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// The fixtures in testdata/classifier are pi's public classifier JSON, copied from
// pi/packages/ai/test/typesafe-system-one.test.ts (ab74d4624).

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/classifier/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestClassifyRequestFixtureRoundTrip(t *testing.T) {
	data := readFixture(t, "request.json")
	var req ClassifyRequest
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatal(err)
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if _, ok := req.Questions["category"].(*ChoiceQuestion); !ok {
		t.Errorf("category is %T, want *ChoiceQuestion", req.Questions["category"])
	}
	if q, ok := req.Questions["satisfaction"].(*ScoreQuestion); !ok || len(q.Criteria) != 3 {
		t.Errorf("satisfaction is %#v, want a three-level *ScoreQuestion", req.Questions["satisfaction"])
	}
	if q, ok := req.Questions["approved"].(*BoolQuestion); !ok || q.Criteria.True != "Approval" {
		t.Errorf("approved is %#v, want *BoolQuestion with true=Approval", req.Questions["approved"])
	}
	out, err := json.Marshal(&req)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, out, data)
}

func TestClassifyResultFixtureRoundTrip(t *testing.T) {
	data := readFixture(t, "result.json")
	var res ClassifyResult
	if err := json.Unmarshal(data, &res); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"category": 0.8, "satisfaction": 0.7, "approved": 0.95}
	for id, c := range want {
		if got := Confidence(res.Answers[id]); got != c {
			t.Errorf("Confidence(%s) = %v, want %v", id, got, c)
		}
	}
	if res.StopReason != ClassifierStop || res.Usage == nil || res.Usage.InputTokens != 308 {
		t.Errorf("result fields not decoded: %+v", res)
	}
	out, err := json.Marshal(&res)
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, out, data)

	var req ClassifyRequest
	if err := json.Unmarshal(readFixture(t, "request.json"), &req); err != nil {
		t.Fatal(err)
	}
	if err := req.CheckAnswers(res.Answers); err != nil {
		t.Errorf("CheckAnswers on pi's answers: %v", err)
	}
}

func TestConfidence(t *testing.T) {
	tests := []struct {
		a    Answer
		want float64
	}{
		{&BoolAnswer{Probability: 0.95}, 0.95},
		{&BoolAnswer{Probability: 0.3}, 0.7},
		{&BoolAnswer{Probability: 0.5}, 0.5},
		{&ChoiceAnswer{Choice: "a", Confidence: 0.6}, 0.6},
		{&ScoreAnswer{Score: 1, Confidence: 0.4}, 0.4},
		{nil, 0},
	}
	for _, tt := range tests {
		if got := Confidence(tt.a); got != tt.want {
			t.Errorf("Confidence(%#v) = %v, want %v", tt.a, got, tt.want)
		}
	}
}

func TestQuestionAndAnswerJSONHaveTypeFirst(t *testing.T) {
	for _, v := range []any{
		ChoiceQuestion{Instructions: "i", Criteria: map[string]string{"a": "A"}},
		ScoreQuestion{Instructions: "i", Criteria: []string{"lo", "hi"}},
		BoolQuestion{Instructions: "i", Criteria: BoolCriteria{True: "y", False: "n"}},
		ChoiceAnswer{Choice: "a"},
		ScoreAnswer{Score: 1},
		BoolAnswer{Probability: 1},
	} {
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(out), `{"type":"`) {
			t.Errorf("%T encodes as %s, want the type first", v, out)
		}
	}
	if out, _ := json.Marshal(Answers(nil)); string(out) != "{}" {
		t.Errorf("nil Answers encodes as %s, want {}", out)
	}
}

func TestUnmarshalQuestionAndAnswerErrors(t *testing.T) {
	for _, in := range []string{`{"type":"noul"}`, `{"instructions":"x"}`, `null`, `{"type":"choice","criteria":["a"]}`} {
		if _, err := UnmarshalQuestion([]byte(in)); err == nil {
			t.Errorf("UnmarshalQuestion(%s) succeeded", in)
		}
	}
	// pi's TypeSafe wire uses "noul"; its public answers use "bool". Only the public form decodes.
	for _, in := range []string{`{"type":"noul","noul":0.9}`, `{"probability":1}`, `{"type":"score","score":"high"}`} {
		if _, err := UnmarshalAnswer([]byte(in)); err == nil {
			t.Errorf("UnmarshalAnswer(%s) succeeded", in)
		}
	}
	var qs Questions
	if err := json.Unmarshal([]byte(`{"x":{"type":"what"}}`), &qs); err == nil || !strings.Contains(err.Error(), `questions["x"]`) {
		t.Errorf("Questions error = %v, want it to name the question", err)
	}
}

func TestClassifyRequestValidate(t *testing.T) {
	ok := func() *ClassifyRequest {
		return &ClassifyRequest{
			State:     json.RawMessage(`{"k":1}`),
			Questions: Questions{"q": &BoolQuestion{Instructions: "i", Criteria: BoolCriteria{True: "y", False: "n"}}},
		}
	}
	if err := ok().Validate(); err != nil {
		t.Fatalf("valid request: %v", err)
	}
	tests := map[string]func(*ClassifyRequest){
		"state not object": func(r *ClassifyRequest) { r.State = json.RawMessage(`[1]`) },
		"state missing":    func(r *ClassifyRequest) { r.State = nil },
		"no questions":     func(r *ClassifyRequest) { r.Questions = nil },
		"nil question":     func(r *ClassifyRequest) { r.Questions["q"] = nil },
		"bool no false": func(r *ClassifyRequest) {
			r.Questions["q"] = &BoolQuestion{Instructions: "i", Criteria: BoolCriteria{True: "y"}}
		},
		"choice one option": func(r *ClassifyRequest) {
			r.Questions["q"] = &ChoiceQuestion{Instructions: "i", Criteria: map[string]string{"a": "A"}}
		},
		"score one level": func(r *ClassifyRequest) {
			r.Questions["q"] = &ScoreQuestion{Instructions: "i", Criteria: []string{"a"}}
		},
		"no instructions": func(r *ClassifyRequest) { r.Questions["q"] = &ScoreQuestion{Criteria: []string{"a", "b"}} },
		"empty score level": func(r *ClassifyRequest) {
			r.Questions["q"] = &ScoreQuestion{Instructions: "i", Criteria: []string{"a", ""}}
		},
	}
	for name, mutate := range tests {
		r := ok()
		mutate(r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: Validate succeeded", name)
		}
	}
}

func TestCheckAnswers(t *testing.T) {
	req := &ClassifyRequest{
		State: json.RawMessage(`{}`),
		Questions: Questions{
			"c": &ChoiceQuestion{Instructions: "i", Criteria: map[string]string{"a": "A", "b": "B"}},
			"s": &ScoreQuestion{Instructions: "i", Criteria: []string{"lo", "mid", "hi"}},
			"b": &BoolQuestion{Instructions: "i", Criteria: BoolCriteria{True: "y", False: "n"}},
		},
	}
	good := func() Answers {
		return Answers{
			"c": &ChoiceAnswer{Choice: "a", Probabilities: map[string]float64{"a": 0.7, "b": 0.3}, Confidence: 0.7},
			"s": &ScoreAnswer{Score: 1.5, Confidence: 0.6},
			"b": &BoolAnswer{Probability: 0.2},
		}
	}
	if err := req.CheckAnswers(good()); err != nil {
		t.Fatalf("good answers: %v", err)
	}
	tests := map[string]func(Answers){
		"missing":           func(a Answers) { delete(a, "s") },
		"nil":               func(a Answers) { a["s"] = nil },
		"extra":             func(a Answers) { a["z"] = &BoolAnswer{} },
		"wrong type":        func(a Answers) { a["b"] = &ScoreAnswer{} },
		"unknown choice":    func(a Answers) { a["c"].(*ChoiceAnswer).Choice = "z" },
		"unknown option p":  func(a Answers) { a["c"].(*ChoiceAnswer).Probabilities["z"] = 0 },
		"probability > 1":   func(a Answers) { a["c"].(*ChoiceAnswer).Probabilities["a"] = 1.2 },
		"choice confidence": func(a Answers) { a["c"].(*ChoiceAnswer).Confidence = -0.1 },
		"score above scale": func(a Answers) { a["s"].(*ScoreAnswer).Score = 2.01 },
		"score below scale": func(a Answers) { a["s"].(*ScoreAnswer).Score = -1 },
		"score confidence":  func(a Answers) { a["s"].(*ScoreAnswer).Confidence = 2 },
		"bool probability":  func(a Answers) { a["b"].(*BoolAnswer).Probability = 1.5 },
	}
	for name, mutate := range tests {
		a := good()
		mutate(a)
		if err := req.CheckAnswers(a); err == nil {
			t.Errorf("%s: CheckAnswers succeeded", name)
		}
	}
}

func TestClassifyResultCalibrated(t *testing.T) {
	r := &ClassifyResult{Uncalibrated: true, Sources: map[string]AnswerSource{"x": {Tier: 0, API: "llama-cpp-classify"}}}
	if !r.Calibrated("x") {
		t.Error("x has a calibrated source, Calibrated = false")
	}
	if r.Calibrated("y") {
		t.Error("y falls back to the result's Uncalibrated, Calibrated = true")
	}
	if !(&ClassifyResult{}).Calibrated("z") {
		t.Error("zero result should be calibrated")
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back ClassifyResult
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !back.Uncalibrated || back.Sources["x"].API != "llama-cpp-classify" {
		t.Errorf("larp extras lost in a round trip: %s", data)
	}
}

// staticClassifier shows the Classifier contract: check the request, answer every question.
type staticClassifier struct{ answers Answers }

func (s staticClassifier) Classify(ctx context.Context, req *ClassifyRequest) (*ClassifyResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if err := req.CheckAnswers(s.answers); err != nil {
		return nil, err
	}
	return &ClassifyResult{API: "static", Answers: s.answers, StopReason: ClassifierStop}, nil
}

func TestClassifierContractExample(t *testing.T) {
	var c Classifier = staticClassifier{answers: Answers{"b": &BoolAnswer{Probability: 0.9}}}
	req := &ClassifyRequest{
		State:     json.RawMessage(`{"cmd":"ls"}`),
		Questions: Questions{"b": &BoolQuestion{Instructions: "safe?", Criteria: BoolCriteria{True: "safe", False: "unsafe"}}},
	}
	res, err := c.Classify(context.Background(), req)
	if err != nil || Confidence(res.Answers["b"]) != 0.9 {
		t.Fatalf("Classify = %+v, %v", res, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Classify(ctx, req); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled Classify err = %v, want context.Canceled", err)
	}
}
