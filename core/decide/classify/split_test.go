package classify

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

// answeringServer answers every bool question it is sent with noul 0.9, and refuses a request
// with more than tooLarge questions the way llama.cpp does (HTTP 500, "too large to process").
// It records the question IDs of each request.
type answeringServer struct {
	*httptest.Server
	tooLarge int

	mu       sync.Mutex
	requests [][]string
}

func newAnsweringServer(t *testing.T, tooLarge int) *answeringServer {
	t.Helper()
	a := &answeringServer{tooLarge: tooLarge}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Questions map[string]json.RawMessage `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ids := slices.Sorted(maps.Keys(body.Questions))
		a.mu.Lock()
		a.requests = append(a.requests, ids)
		a.mu.Unlock()
		if a.tooLarge > 0 && len(ids) > a.tooLarge {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"input (%d tokens) is too large to process. increase the physical batch size (current batch size: 2048)"}}`, 130*len(ids))
			return
		}
		answers := map[string]any{}
		for _, id := range ids {
			answers[id] = map[string]any{"type": "noul", "noul": 0.9, "confidence": 0.9}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]any{"input_tokens": 10, "total_input_tokens": 10}})
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *answeringServer) sent() [][]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.requests)
}

// boolQuestions asks n bool questions named by name(i).
func boolQuestions(n int, name func(i int) string) *contract.ClassifyRequest {
	qs := contract.Questions{}
	for i := range n {
		qs[name(i)] = &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "y", False: "n"}}
	}
	return &contract.ClassifyRequest{State: json.RawMessage(`{}`), Questions: qs}
}

func toolName(i int) string {
	return fmt.Sprintf("tool:mcp__everything__get_resource_reference_%02d", i)
}

// The tools and skills hooks name questions "tool:<name>" and "skill:<name>", which the Gemini
// Decisions API refuses; they are sent as q0, q1, … and the answers come back under the hooks'
// IDs (B1 of the Sprints 19-20 live runs).
func TestGeminiRenamesQuestionIDs(t *testing.T) {
	srv := newAnsweringServer(t, 0)
	g := &Gemini{BaseURL: srv.URL, APIKey: "k"}
	req := boolQuestions(3, func(i int) string {
		return []string{"tool:mcp__fs__read_file", "skill:regex", strings.Repeat("x", 65)}[i]
	})
	res, err := g.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(res.Answers)); !slices.Equal(got, slices.Sorted(maps.Keys(req.Questions))) {
		t.Errorf("answers for %v", got)
	}
	valid := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	for _, ids := range srv.sent() {
		for _, id := range ids {
			if !valid.MatchString(id) {
				t.Errorf("sent question ID %q", id)
			}
		}
	}
	// IDs the API takes are sent as they are.
	srv2 := newAnsweringServer(t, 0)
	if _, err := (&Gemini{BaseURL: srv2.URL, APIKey: "k"}).Classify(context.Background(), boolRequest()); err != nil {
		t.Fatal(err)
	}
	if got := srv2.sent(); len(got) != 1 || !slices.Equal(got[0], []string{"a"}) {
		t.Errorf("sent %v, want [[a]]", got)
	}
}

// A server that refuses a request as too large gets it again in halves until each part fits,
// and the answers and usage of the parts are merged (B2: d1 on llama.cpp with a 2048-token batch
// refused the tools hook's 16 questions).
func TestSystemOneHalvesARequestTooLarge(t *testing.T) {
	srv := newAnsweringServer(t, 5)
	s := &SystemOne{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m"}
	req := boolQuestions(16, toolName)
	res, err := s.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Answers) != 16 {
		t.Fatalf("%d answers", len(res.Answers))
	}
	sent := srv.sent()
	// 16 refused, 8 refused, 4 and 4, 8 refused, 4 and 4.
	if len(sent) != 7 || len(sent[0]) != 16 {
		t.Errorf("requests of %v questions", sizes(sent))
	}
	if res.Usage == nil || res.Usage.InputTokens != 40 {
		t.Errorf("usage %+v, want the four answered parts' 40 input tokens", res.Usage)
	}
}

// One question that is still too large is an error, not an endless split.
func TestSplitStopsAtOneQuestion(t *testing.T) {
	calls := 0
	once := func(context.Context, *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
		calls++
		return nil, &contract.ProviderError{Status: 500, Message: "input (9999 tokens) is too large to process"}
	}
	_, err := classifySplit(context.Background(), boolQuestions(4, toolName), 0, once)
	if err == nil || calls != 3 { // 4 refused, then 2 refused, then 1 refused: stop
		t.Errorf("err %v after %d calls", err, calls)
	}
	// Other errors are not split.
	calls = 0
	_, err = classifySplit(context.Background(), boolQuestions(4, toolName), 0, func(context.Context, *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
		calls++
		return nil, &contract.ProviderError{Status: 401, Message: "bad key"}
	})
	if err == nil || calls != 1 {
		t.Errorf("auth error: err %v after %d calls", err, calls)
	}
}

// MaxQuestions sends at most that many questions per request; Gemini splits above its API's
// limit of 1000 instead of refusing.
func TestMaxQuestionsSplitsUpFront(t *testing.T) {
	srv := newAnsweringServer(t, 0)
	s := &SystemOne{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m", MaxQuestions: 6}
	res, err := s.Classify(context.Background(), boolQuestions(16, toolName))
	if err != nil || len(res.Answers) != 16 {
		t.Fatalf("%v, %d answers", err, len(res.Answers))
	}
	if got := sizes(srv.sent()); !slices.Equal(got, []int{6, 6, 4}) {
		t.Errorf("requests of %v questions", got)
	}

	gsrv := newAnsweringServer(t, 0)
	gres, err := (&Gemini{BaseURL: gsrv.URL, APIKey: "k"}).Classify(context.Background(), boolQuestions(geminiMaxQuestions+1, func(i int) string { return fmt.Sprintf("q%04d", i) }))
	if err != nil || len(gres.Answers) != geminiMaxQuestions+1 {
		t.Fatalf("gemini: %v", err)
	}
	if got := sizes(gsrv.sent()); !slices.Equal(got, []int{geminiMaxQuestions, 1}) {
		t.Errorf("gemini requests of %v questions", got)
	}
}

func sizes(reqs [][]string) []int {
	var n []int
	for _, r := range reqs {
		n = append(n, len(r))
	}
	return n
}
