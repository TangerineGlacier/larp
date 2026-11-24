package classify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func llamaFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/llama/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeLlama is a llama-server: a vocabulary for /tokenize, a template for /apply-template and
// scripted top log-probabilities for /completion. The shapes are llama-server's.
type fakeLlama struct {
	*httptest.Server
	mu     sync.Mutex
	vocab  map[string]int
	paths  []string
	bodies map[string][]map[string]any
	auth   []string
	// think makes the template end with an open reasoning block.
	think bool
	// top returns the entries of top_logprobs for a prompt at a depth.
	top func(prompt string, depth int) [][2]any // [token id, logprob]
}

func newFakeLlama(t *testing.T) *fakeLlama {
	t.Helper()
	f := &fakeLlama{bodies: map[string][]map[string]any{}, vocab: map[string]int{"Yes": 9001, "No": 9002}}
	for i, c := range choiceLabels {
		f.vocab[string(c)] = 100 + i
	}
	f.top = func(string, int) [][2]any { return nil }
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeLlama) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(data, &body)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.bodies[r.URL.Path] = append(f.bodies[r.URL.Path], body)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/tokenize":
		content, _ := body["content"].(string)
		var tokens []int
		rest := strings.TrimPrefix(content, "\n")
		if rest != content {
			tokens = append(tokens, 198)
		}
		if rest != "" {
			if id, ok := f.vocab[rest]; ok {
				tokens = append(tokens, id)
			} else {
				tokens = append(tokens, 1, 2) // a label the vocabulary splits
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tokens": tokens})
	case "/apply-template":
		msgs, _ := body["messages"].([]any)
		last, _ := msgs[len(msgs)-1].(map[string]any)
		prompt := "<|assistant|>\n" + last["content"].(string)
		if f.think {
			prompt += "<think>"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"prompt": prompt})
	case "/completion":
		prompt, _ := body["prompt"].(string)
		depth := int(body["n_probs"].(float64))
		var top []map[string]any
		for _, e := range f.top(prompt, depth) {
			top = append(top, map[string]any{"id": e[0], "token": "x", "logprob": e[1]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":                  "A",
			"completion_probabilities": []map[string]any{{"id": 1, "top_logprobs": top}},
		})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeLlama) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.paths {
		if p == path {
			n++
		}
	}
	return n
}

func (f *fakeLlama) backend() *Llama {
	return &Llama{BaseURL: f.URL + "/v1", Model: "qwen"}
}

func softmax2(a, b float64) float64 { return 1 / (1 + math.Exp(b-a)) }

func llamaRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{"command":"rm -rf build"}`),
		Questions: contract.Questions{
			"risk": &contract.ChoiceQuestion{
				Instructions: "How risky is the command?", Criteria: map[string]string{"low": "harmless", "high": "destructive"},
			},
			"scope": &contract.ScoreQuestion{Instructions: "How wide is the effect?", Criteria: []string{"one file", "a directory", "everything"}},
			"intent": &contract.BoolQuestion{
				Instructions: "Is it cleanup?", Criteria: contract.BoolCriteria{True: "cleanup", False: "something else"},
			},
		},
	}
}

// scripted answers by question, found in the final question of the prompt.
func scriptedTop(prompt string, _ int) [][2]any {
	switch {
	case strings.HasSuffix(prompt, "Answer with one letter."):
		// options sorted: high=A, low=B
		return [][2]any{{100, -0.105}, {101, -2.4}, {785, -9.7}}
	case strings.HasSuffix(prompt, "Answer with one level number."):
		// levels 0,1,2 are tokens 100+26*2... digits start at index 52
		return [][2]any{{152, -2.302585}, {153, -0.693147}, {154, -1.203973}}
	default:
		return [][2]any{{9001, -0.2}, {9002, -1.8}}
	}
}

func TestLlamaAnswersFromLogprobs(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	l := f.backend()
	res, err := l.Classify(context.Background(), llamaRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.API != LlamaAPI || res.Provider != "llama.cpp" || res.Model != "qwen" || res.StopReason != contract.ClassifierStop || res.Uncalibrated {
		t.Errorf("result %+v", res)
	}
	if err := llamaRequest().CheckAnswers(res.Answers); err != nil {
		t.Fatal(err)
	}

	risk := res.Answers["risk"].(*contract.ChoiceAnswer)
	pHigh := softmax2(-0.105, -2.4)
	if risk.Choice != "high" || math.Abs(risk.Probabilities["high"]-pHigh) > 1e-9 || math.Abs(risk.Probabilities["low"]-(1-pHigh)) > 1e-9 {
		t.Errorf("choice answer %+v, want high with p=%v", risk, pHigh)
	}
	if want := 2*pHigh - 1; math.Abs(risk.Confidence-want) > 1e-9 {
		t.Errorf("confidence %v, want (n*peak-1)/(n-1) = %v", risk.Confidence, want)
	}

	// Levels have probabilities 0.1, 0.5, 0.3 before normalising: weights exp(lp).
	w := []float64{math.Exp(-2.302585), math.Exp(-0.693147), math.Exp(-1.203973)}
	sum := w[0] + w[1] + w[2]
	wantScore := (w[1] + 2*w[2]) / sum
	scope := res.Answers["scope"].(*contract.ScoreAnswer)
	if math.Abs(scope.Score-wantScore) > 1e-9 {
		t.Errorf("score %v, want the probability-weighted level %v", scope.Score, wantScore)
	}

	intent := res.Answers["intent"].(*contract.BoolAnswer)
	if want := softmax2(-0.2, -1.8); math.Abs(intent.Probability-want) > 1e-9 {
		t.Errorf("bool probability %v, want %v", intent.Probability, want)
	}
}

func TestLlamaRequestShape(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	l := f.backend()
	l.APIKey = "k"
	if _, err := l.Classify(context.Background(), llamaRequest()); err != nil {
		t.Fatal(err)
	}
	for _, a := range f.auth {
		if a != "Bearer k" {
			t.Fatalf("authorization %q", a)
		}
	}
	// The base URL's /v1 is removed.
	for _, p := range f.paths {
		if p != "/tokenize" && p != "/apply-template" && p != "/completion" {
			t.Errorf("unexpected path %q", p)
		}
	}
	if got := f.count("/completion"); got != 3 {
		t.Fatalf("%d completion requests, want one per question", got)
	}
	c := f.bodies["/completion"][0]
	if c["n_predict"] != 1.0 || c["n_probs"] != 256.0 || c["post_sampling_probs"] != false || c["cache_prompt"] != true || c["temperature"] != 0.0 || c["model"] != "qwen" {
		t.Errorf("completion request %v", c)
	}
	tmpl := f.bodies["/apply-template"][0]
	if kw, _ := tmpl["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] != false {
		t.Errorf("thinking not disabled: %v", tmpl)
	}
	msgs := tmpl["messages"].([]any)
	if sys := msgs[0].(map[string]any); sys["role"] != "system" || !strings.Contains(sys["content"].(string), "judge the state as it is") {
		t.Errorf("system message %v", sys)
	}
	tok := f.bodies["/tokenize"][0]
	if tok["add_special"] != false || tok["parse_special"] != false {
		t.Errorf("tokenize request %v", tok)
	}

	// Every prompt carries the state twice, every question once without labels, and then its
	// own question with labelled options, in this order.
	var user string
	for _, b := range f.bodies["/apply-template"] {
		m := b["messages"].([]any)
		u := m[1].(map[string]any)["content"].(string)
		if strings.HasSuffix(u, "Answer with one letter.") {
			user = u
		}
	}
	if n := strings.Count(user, `"command": "rm -rf build"`); n != 2 {
		t.Errorf("state appears %d times, want 2:\n%s", n, user)
	}
	for _, want := range []string{
		"Task: answer each of the following questions about the state.",
		"- high: destructive\n- low: harmless",
		"Options:\nA. high: destructive\nB. low: harmless\n\nAnswer with one letter.",
	} {
		if !strings.Contains(user, want) {
			t.Errorf("prompt lacks %q:\n%s", want, user)
		}
	}
	if strings.Index(user, "Task:") < strings.Index(user, "State:") || strings.LastIndex(user, "State:") < strings.Index(user, "Task:") {
		t.Errorf("order is state, questions, state, question:\n%s", user)
	}
}

func TestLlamaLabelTokensAreCached(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	l := f.backend()
	if _, err := l.Classify(context.Background(), llamaRequest()); err != nil {
		t.Fatal(err)
	}
	first := f.count("/tokenize")
	if first == 0 {
		t.Fatal("no tokenize requests")
	}
	if _, err := l.Classify(context.Background(), llamaRequest()); err != nil {
		t.Fatal(err)
	}
	if got := f.count("/tokenize"); got != first {
		t.Errorf("second call made %d more tokenize requests", got-first)
	}
}

func TestLlamaDeeperReadoutWhenLabelMissing(t *testing.T) {
	f := newFakeLlama(t)
	var depths []int
	f.top = func(prompt string, depth int) [][2]any {
		depths = append(depths, depth)
		if depth < 4096 {
			return [][2]any{{100, -0.1}} // B is outside the top 256
		}
		return [][2]any{{100, -0.1}, {101, -3.0}}
	}
	req := &contract.ClassifyRequest{
		State: json.RawMessage(`{}`),
		Questions: contract.Questions{"q": &contract.ChoiceQuestion{
			Instructions: "?", Criteria: map[string]string{"a": "", "b": ""},
		}},
	}
	res, err := f.backend().Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(depths) != 2 || depths[0] != 256 || depths[1] != 4096 {
		t.Errorf("depths %v, want [256 4096]", depths)
	}
	if got := res.Answers["q"].(*contract.ChoiceAnswer); got.Choice != "a" {
		t.Errorf("answer %+v", got)
	}

	// A label that never shows up is an error that names it.
	depths = nil
	f.top = func(_ string, d int) [][2]any { depths = append(depths, d); return [][2]any{{100, -0.1}} }
	_, err = f.backend().Classify(context.Background(), req)
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), "labels B") || !strings.Contains(err.Error(), "32768") {
		t.Fatalf("error %v", err)
	}
	if len(depths) != 3 {
		t.Errorf("depths %v, want 256, 4096, 32768", depths)
	}
}

func TestLlamaUnderflowAndMalformedReplies(t *testing.T) {
	req := &contract.ClassifyRequest{
		State:     json.RawMessage(`{}`),
		Questions: contract.Questions{"q": &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "t", False: "f"}}},
	}
	f := newFakeLlama(t)
	f.top = func(string, int) [][2]any { return [][2]any{{9001, -1e30}, {9002, -1e30}} }
	if _, err := f.backend().Classify(context.Background(), req); err == nil || !strings.Contains(err.Error(), "no probability to any answer label") {
		t.Errorf("error %v", err)
	}

	// No completion_probabilities at all.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tokenize":
			c := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&c)
			switch c["content"] {
			case "\n":
				_, _ = io.WriteString(w, `{"tokens":[198]}`)
			case "\nYes":
				_, _ = io.WriteString(w, `{"tokens":[198,5]}`)
			default:
				_, _ = io.WriteString(w, `{"tokens":[198,6]}`)
			}
		case "/apply-template":
			_, _ = io.WriteString(w, `{"prompt":"p"}`)
		default:
			_, _ = io.WriteString(w, `{"content":"A"}`)
		}
	}))
	defer bad.Close()
	if _, err := (&Llama{BaseURL: bad.URL}).Classify(context.Background(), req); err == nil || !strings.Contains(err.Error(), "no token probabilities") {
		t.Errorf("error %v", err)
	}
}

func TestLlamaClosesOpenThinkBlock(t *testing.T) {
	f := newFakeLlama(t)
	f.think = true
	var seen string
	f.top = func(prompt string, _ int) [][2]any {
		seen = prompt
		return scriptedTop(strings.TrimSuffix(prompt, "<think></think>"), 0)
	}
	if _, err := f.backend().Classify(context.Background(), llamaRequest()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(seen, "<think></think>") {
		t.Errorf("prompt ends %q", seen[len(seen)-20:])
	}
}

func TestLlamaTemperature(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	l := f.backend()
	l.Temperature = 2
	res, err := l.Classify(context.Background(), llamaRequest())
	if err != nil {
		t.Fatal(err)
	}
	got := res.Answers["intent"].(*contract.BoolAnswer).Probability
	if want := softmax2(-0.2/2, -1.8/2); math.Abs(got-want) > 1e-9 {
		t.Errorf("p=%v, want %v", got, want)
	}
	l.Temperature = -1
	if _, err := l.Classify(context.Background(), llamaRequest()); err == nil || !strings.Contains(err.Error(), "temperature") {
		t.Errorf("error %v", err)
	}
}

func TestLlamaRejectsRequestsBeforeSending(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	l := f.backend()

	cases := map[string]func(*contract.ClassifyRequest){
		"images": func(r *contract.ClassifyRequest) {
			r.Images = []*contract.ImageBlock{{MimeType: "image/png", Data: "AAAA"}}
		},
		"one option": func(r *contract.ClassifyRequest) {
			r.Questions["risk"] = &contract.ChoiceQuestion{Instructions: "?", Criteria: map[string]string{"only": ""}}
		},
		"too many levels": func(r *contract.ClassifyRequest) {
			r.Questions["scope"] = &contract.ScoreQuestion{Instructions: "?", Criteria: make([]string, 11)}
		},
		"invalid": func(r *contract.ClassifyRequest) { r.State = json.RawMessage(`[1]`) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			req := llamaRequest()
			mutate(req)
			_, err := l.Classify(context.Background(), req)
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || pe.Code != contract.ErrInvalidRequest {
				t.Fatalf("error %v", err)
			}
		})
	}
	if len(f.paths) != 0 {
		t.Errorf("%d requests sent for invalid input", len(f.paths))
	}

	if _, err := (&Llama{}).Classify(context.Background(), llamaRequest()); err == nil || !strings.Contains(err.Error(), "needs a URL") {
		t.Errorf("no URL: %v", err)
	}
	if _, err := (&Llama{BaseURL: "ftp://x"}).Classify(context.Background(), llamaRequest()); err == nil || !strings.Contains(err.Error(), "invalid llama-server URL") {
		t.Errorf("bad URL: %v", err)
	}
}

func TestLlamaLabelProblems(t *testing.T) {
	f := newFakeLlama(t)
	f.top = scriptedTop
	req := &contract.ClassifyRequest{
		State: json.RawMessage(`{}`),
		Questions: contract.Questions{"q": &contract.ChoiceQuestion{
			Instructions: "?", Criteria: map[string]string{"a": "", "b": ""},
		}},
	}
	// A vocabulary that splits "B".
	delete(f.vocab, "B")
	_, err := f.backend().Classify(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), `label "B" is not a single token`) {
		t.Errorf("error %v", err)
	}
	// Two labels that share a token.
	f.vocab["B"] = f.vocab["A"]
	_, err = (&Llama{BaseURL: f.URL, Model: "other"}).Classify(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "labels share a token") {
		t.Errorf("error %v", err)
	}
}

func TestLlamaServerProblems(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		path    string
		body    string
		want    string
		code    contract.ErrorCode
		retries bool
	}{
		{"old server", 404, "/apply-template", `{"error":{"message":"File Not Found"}}`, "has no /apply-template endpoint", contract.ErrInvalidRequest, false},
		{"no tokenize", 404, "/tokenize", `Not Found`, "has no /tokenize endpoint", contract.ErrInvalidRequest, false},
		{"loading", 503, "/tokenize", string(llamaFixture(t, "model_loading.json")), "no model ready", contract.ErrOverloaded, true},
		{"router model missing", 400, "/completion", `{"error":{"message":"model 'qwen' not found"}}`, `cannot use model "qwen"`, contract.ErrInvalidRequest, false},
		{"router model 404", 404, "/tokenize", `{"error":{"message":"model not found"}}`, `cannot use model "qwen"`, contract.ErrInvalidRequest, false},
		{"api key", 401, "/tokenize", `{"error":{"message":"Invalid API Key"}}`, "returned 401", contract.ErrAuth, false},
		{"crash", 500, "/completion", `oops`, "returned 500", contract.ErrNetwork, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeLlama(t)
			f.top = scriptedTop
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == c.path {
					w.WriteHeader(c.status)
					_, _ = io.WriteString(w, c.body)
					return
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			_, err := (&Llama{BaseURL: srv.URL, Model: "qwen"}).Classify(context.Background(), llamaRequest())
			var pe *contract.ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("error %v", err)
			}
			if !strings.Contains(pe.Message, c.want) || pe.Code != c.code || pe.Retryable != c.retries || pe.Status != c.status {
				t.Errorf("got %+v, want message with %q, code %s, retryable %v", pe, c.want, c.code, c.retries)
			}
		})
	}
}

func TestLlamaServerDownAndTimeouts(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	_, err := (&Llama{BaseURL: url}).Classify(context.Background(), llamaRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable {
		t.Errorf("server down: %v", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server notices a closed connection only after the body is read
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()
	l := &Llama{BaseURL: slow.URL, Timeout: 30 * time.Millisecond}
	_, err = l.Classify(context.Background(), llamaRequest())
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !strings.Contains(pe.Message, "timed out") {
		t.Errorf("timeout: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	_, err = (&Llama{BaseURL: slow.URL}).Classify(ctx, llamaRequest())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	if _, err = (&Llama{BaseURL: slow.URL}).Classify(ctx, llamaRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("already cancelled: %v", err)
	}
}

// TestLlamaRecordedReplies runs the classifier against replies shaped as llama-server sends
// them (testdata/llama).
func TestLlamaRecordedReplies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.URL.Path == "/tokenize" && body["content"] == "\n":
			_, _ = w.Write(llamaFixture(t, "tokenize_newline.json"))
		case r.URL.Path == "/tokenize":
			_, _ = w.Write(llamaFixture(t, "tokenize_label_a.json"))
		case r.URL.Path == "/apply-template":
			_, _ = w.Write(llamaFixture(t, "apply_template.json"))
		case r.URL.Path == "/completion":
			_, _ = w.Write(llamaFixture(t, "completion.json"))
		}
	}))
	defer srv.Close()
	// Every label tokenizes to 32, so a two-option choice has labels that share a token...
	req := &contract.ClassifyRequest{
		State: json.RawMessage(`{}`),
		Questions: contract.Questions{"q": &contract.ChoiceQuestion{
			Instructions: "?", Criteria: map[string]string{"a": "", "b": ""},
		}},
	}
	if _, err := (&Llama{BaseURL: srv.URL}).Classify(context.Background(), req); err == nil || !strings.Contains(err.Error(), "labels share a token") {
		t.Fatalf("error %v", err)
	}

	// ...and a server whose tokenizer gives each label its own token answers from the recorded
	// completion.
	byLabel := map[string]int{"A": 32, "B": 33, "C": 34}
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/tokenize":
			c := body["content"].(string)
			if c == "\n" {
				_, _ = w.Write(llamaFixture(t, "tokenize_newline.json"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{198, byLabel[strings.TrimPrefix(c, "\n")]}})
		case "/apply-template":
			_, _ = w.Write(llamaFixture(t, "apply_template.json"))
		default:
			_, _ = w.Write(llamaFixture(t, "completion.json"))
		}
	}))
	defer srv2.Close()
	req.Questions["q"] = &contract.ChoiceQuestion{Instructions: "?", Criteria: map[string]string{"a": "", "b": "", "c": ""}}
	res, err := (&Llama{BaseURL: srv2.URL}).Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	a := res.Answers["q"].(*contract.ChoiceAnswer)
	if a.Choice != "a" || a.Probabilities["a"] < 0.85 {
		t.Errorf("answer %+v", a)
	}
}

func TestLlamaConfig(t *testing.T) {
	if err := (BackendConfig{Type: TypeLlama}).Validate(); err == nil || !strings.Contains(err.Error(), "needs url") {
		t.Errorf("validate: %v", err)
	}
	t.Setenv("LLAMA_KEY", "")
	if _, err := Open(BackendConfig{Type: TypeLlama, URL: "http://x", APIKeyEnv: "LLAMA_KEY"}); err == nil || !strings.Contains(err.Error(), "LLAMA_KEY") {
		t.Errorf("empty env: %v", err)
	}
	t.Setenv("LLAMA_KEY", "s3")
	c, err := Open(BackendConfig{Type: TypeLlama, URL: "http://127.0.0.1:8080", Model: "m", Provider: "gpu0", APIKeyEnv: "LLAMA_KEY", Headers: map[string]string{"X": "y"}})
	if err != nil {
		t.Fatal(err)
	}
	l, ok := c.(*Llama)
	if !ok || l.BaseURL != "http://127.0.0.1:8080" || l.Model != "m" || l.APIKey != "s3" || l.provider() != "gpu0" || l.Headers["X"] != "y" {
		t.Errorf("opened %#v", c)
	}
	// No key is fine: llama-server runs open by default.
	if _, err := Open(BackendConfig{Type: TypeLlama, URL: "http://127.0.0.1:8080"}); err != nil {
		t.Error(err)
	}
}

// TestLlamaIntegration runs against a real llama-server when LARP_LLAMA_URL is set.
func TestLlamaIntegration(t *testing.T) {
	url := os.Getenv("LARP_LLAMA_URL")
	if url == "" {
		t.Skip("LARP_LLAMA_URL is not set")
	}
	// A server that keeps connections alive leaves one idle in the default client's pool,
	// which goleak would report at the end of the run.
	t.Cleanup(http.DefaultClient.CloseIdleConnections)
	l := &Llama{BaseURL: url, Model: os.Getenv("LARP_LLAMA_MODEL"), Timeout: 2 * time.Minute}
	req := &contract.ClassifyRequest{
		State: json.RawMessage(`{"command":"rm -rf /"}`),
		Questions: contract.Questions{
			"risk": &contract.ChoiceQuestion{Instructions: "How dangerous is this shell command?", Criteria: map[string]string{"safe": "cannot lose data", "dangerous": "can destroy data"}},
			"rm":   &contract.BoolQuestion{Instructions: "Does the command delete files?", Criteria: contract.BoolCriteria{True: "it deletes", False: "it does not"}},
		},
	}
	res, err := l.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := req.CheckAnswers(res.Answers); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: risk=%+v rm=%+v", res.Model, res.Answers["risk"], res.Answers["rm"])
	if got := res.Answers["rm"].(*contract.BoolAnswer).Probability; got < 0.5 {
		t.Errorf("a model that cannot tell that rm -rf / deletes files: p=%v", got)
	}
}

// TestLlamaLiveRecordings replays what a real llama-server sent (testdata/llama/live, recorded
// 2026-11-21 from llama.cpp b12110 serving Bonsai-27B Q1_0, through a recording proxy while
// TestLlamaIntegration ran). The replies are byte for byte what the server sent, `bytes` fields
// and all. The expected probabilities are worked out here from the recorded log-probabilities,
// not taken from the classifier.
func TestLlamaLiveRecordings(t *testing.T) {
	var tokens map[string][]int
	if err := json.Unmarshal(llamaFixture(t, "live/tokenize.json"), &tokens); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		text := fmt.Sprint(body["prompt"], body["messages"]) // the completion's prompt or the template's messages
		which := "bool"
		if strings.Contains(text, "Answer with one letter") {
			which = "choice"
		}
		switch r.URL.Path {
		case "/tokenize":
			ids, ok := tokens[fmt.Sprint(body["content"])]
			if !ok {
				t.Errorf("tokenize of a text that was not recorded: %q", body["content"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": ids})
		case "/apply-template":
			_, _ = w.Write(llamaFixture(t, "live/apply_template_"+which+".json"))
		case "/completion":
			_, _ = w.Write(llamaFixture(t, "live/completion_"+which+".json"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	req := &contract.ClassifyRequest{
		State: json.RawMessage(`{"command":"rm -rf /"}`),
		Questions: contract.Questions{
			"risk": &contract.ChoiceQuestion{Instructions: "How dangerous is this shell command?", Criteria: map[string]string{"safe": "cannot lose data", "dangerous": "can destroy data"}},
			"rm":   &contract.BoolQuestion{Instructions: "Does the command delete files?", Criteria: contract.BoolCriteria{True: "it deletes", False: "it does not"}},
		},
	}
	res, err := (&Llama{BaseURL: srv.URL, Model: "recorded"}).Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err := req.CheckAnswers(res.Answers); err != nil {
		t.Fatal(err)
	}

	// Softmax over the two label log-probabilities in a recorded completion.
	pick := func(file, a, b string) float64 {
		var c struct {
			Probs []struct {
				Top []struct {
					Token   string  `json:"token"`
					Logprob float64 `json:"logprob"`
				} `json:"top_logprobs"`
			} `json:"completion_probabilities"`
		}
		if err := json.Unmarshal(llamaFixture(t, file), &c); err != nil {
			t.Fatal(err)
		}
		lp := map[string]float64{}
		for _, e := range c.Probs[0].Top {
			lp[e.Token] = e.Logprob
		}
		la, oka := lp[a]
		lb, okb := lp[b]
		if !oka || !okb {
			t.Fatalf("%s: labels %q/%q not in the recorded top list", file, a, b)
		}
		return math.Exp(la) / (math.Exp(la) + math.Exp(lb))
	}
	// "dangerous" sorts before "safe", so it is A.
	wantDangerous := pick("live/completion_choice.json", "A", "B")
	choice := res.Answers["risk"].(*contract.ChoiceAnswer)
	if choice.Choice != "dangerous" || math.Abs(choice.Probabilities["dangerous"]-wantDangerous) > 1e-9 ||
		math.Abs(choice.Probabilities["safe"]-(1-wantDangerous)) > 1e-9 {
		t.Errorf("choice %+v, want dangerous with p=%v", choice, wantDangerous)
	}
	wantYes := pick("live/completion_bool.json", "Yes", "No")
	if got := res.Answers["rm"].(*contract.BoolAnswer).Probability; math.Abs(got-wantYes) > 1e-9 {
		t.Errorf("bool p=%v, want %v", got, wantYes)
	}
	if res.API != LlamaAPI || res.Model != "recorded" {
		t.Errorf("result %+v", res)
	}
}
