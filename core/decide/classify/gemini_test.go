package classify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func geminiFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/gemini/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (s *server) gemini() *Gemini {
	return &Gemini{BaseURL: s.URL + "/v1beta/", APIKey: "secret"}
}

func TestGeminiWireFormat(t *testing.T) {
	s := newServer(t, 200, geminiFixture(t, "reply.json"))
	b := s.gemini()
	b.Pricing = &contract.ModelPricing{InputPerMTok: 0.10}
	req := piRequest()
	req.State = json.RawMessage("{\n  \"text\": \"The deployment succeeded, thank you.\"\n}") // sent compacted
	res, err := b.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if s.path != "/v1beta/decisions" {
		t.Errorf("path %q", s.path)
	}
	if got := s.headers.Get("x-goog-api-key"); got != "secret" {
		t.Errorf("x-goog-api-key %q", got)
	}
	if got := s.headers.Get("Authorization"); got != "" {
		t.Errorf("the key was also sent as Authorization %q", got)
	}
	if got := s.headers.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type %q", got)
	}
	if diff := cmp.Diff(canonical(t, geminiFixture(t, "request.json")), canonical(t, s.body)); diff != "" {
		t.Errorf("request body (-want +got):\n%s", diff)
	}
	if res.API != GeminiAPI || res.Provider != "google" || res.Model != DefaultGeminiModel || res.StopReason != contract.ClassifierStop {
		t.Errorf("result %+v", res)
	}
	want := contract.Answers{
		"category":     &contract.ChoiceAnswer{Choice: "success", Probabilities: map[string]float64{"success": 0.97, "failure": 0.03}, Confidence: 0.97},
		"satisfaction": &contract.ScoreAnswer{Score: 1.8, Confidence: 0.85},
		"approved":     &contract.BoolAnswer{Probability: 0.99},
	}
	if diff := cmp.Diff(want, res.Answers); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
	if !res.Calibrated("category") || !res.Calibrated("approved") {
		t.Error("Gemini answers are calibrated")
	}
	if u := res.Usage; u == nil || u.InputTokens != 412 || u.OutputTokens != 0 || u.TotalTokens != 412 {
		t.Fatalf("usage %+v", u)
	}
	if got := res.Usage.Cost.Total; got < 0.0000411 || got > 0.0000413 {
		t.Errorf("cost %v, want 412 tokens at $0.10/M = 0.0000412", got)
	}
}

func TestGeminiModelAndProvider(t *testing.T) {
	s := newServer(t, 200, []byte(`{"answers":{"a":{"type":"noul","noul":0.01,"confidence":0.99}}}`))
	b := s.gemini()
	b.Model, b.Provider = "gemini-decision-2", "vertex"
	req := &contract.ClassifyRequest{State: json.RawMessage(`{}`), Questions: contract.Questions{
		"a": &contract.BoolQuestion{Instructions: "Is it on fire?", Criteria: contract.BoolCriteria{True: "Flames", False: "No flames"}},
	}}
	res, err := b.Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Questions map[string]json.RawMessage `json:"questions"`
	}
	if err := json.Unmarshal(s.body, &body); err != nil {
		t.Fatal(err)
	}
	want := `{"type":"noul","instructions":"Is it on fire?","criteria":{"true_description":"Flames","false_description":"No flames"}}`
	if diff := cmp.Diff(want, string(body.Questions["a"])); diff != "" {
		t.Errorf("question (-want +got):\n%s", diff)
	}
	if !strings.Contains(string(s.body), `"model":"gemini-decision-2"`) {
		t.Errorf("model not sent: %s", s.body)
	}
	if res.Model != "gemini-decision-2" || res.Provider != "vertex" || res.Usage != nil {
		t.Errorf("%+v", res)
	}
}

func TestGeminiImages(t *testing.T) {
	s := newServer(t, 200, []byte(`{"answers":{"a":{"type":"noul","noul":0.5,"confidence":0.5}}}`))
	req := boolRequest()
	req.Images = []*contract.ImageBlock{{MimeType: "image/png", Data: "cG5n"}, {MimeType: "image/webp", Data: "d2VicA=="}}
	if _, err := s.gemini().Classify(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Input []map[string]string `json:"input"`
	}
	if err := json.Unmarshal(s.body, &body); err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{
		{"type": "text", "text": "{}"},
		{"type": "image", "data": "cG5n", "mime_type": "image/png"},
		{"type": "image", "data": "d2VicA==", "mime_type": "image/webp"},
	}
	if diff := cmp.Diff(want, body.Input); diff != "" {
		t.Errorf("input (-want +got):\n%s", diff)
	}
}

func TestGeminiErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		code      contract.ErrorCode
		retryable bool
		contains  []string
	}{
		{
			"safety", 400, `{"error":{"code":"safety","message":"Request blocked due to safety violations (harmful content)."}}`,
			contract.ErrInvalidRequest, false,
			[]string{"blocked", "(safety)", "harmful content"},
		},
		{
			"image safety", 400, `{"error":{"code":"image_safety","message":"Image blocked."}}`,
			contract.ErrInvalidRequest, false,
			[]string{"(image_safety)", "Image blocked."},
		},
		{
			"limit", 400, `{"error":{"code":400,"message":"too many questions"}}`,
			contract.ErrInvalidRequest, false,
			[]string{"too many questions"},
		},
		{"auth", 401, `{"error":{"code":401,"message":"API key not valid"}}`, contract.ErrAuth, false, []string{"API key not valid"}},
		{"forbidden", 403, `{"error":{"message":"permission denied"}}`, contract.ErrAuth, false, []string{"permission denied"}},
		{"rate limit", 429, `{"error":{"code":429,"message":"RESOURCE_EXHAUSTED"}}`, contract.ErrRateLimit, true, []string{"RESOURCE_EXHAUSTED"}},
		{"overloaded", 503, ``, contract.ErrOverloaded, true, []string{"503"}},
		{"server error", 500, `oops`, contract.ErrNetwork, true, []string{"oops"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(t, tc.status, []byte(tc.body))
			res, err := s.gemini().Classify(context.Background(), boolRequest())
			if res != nil {
				t.Errorf("result with error: %+v", res)
			}
			var pe *contract.ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("error %T %v", err, err)
			}
			if pe.Code != tc.code || pe.Retryable != tc.retryable || pe.Status != tc.status {
				t.Errorf("got %+v", pe)
			}
			for _, c := range tc.contains {
				if !strings.Contains(pe.Message, c) {
					t.Errorf("message %q lacks %q", pe.Message, c)
				}
			}
			if strings.Contains(pe.Message, "secret") {
				t.Errorf("the key is in the error: %q", pe.Message)
			}
		})
	}
}

func TestGeminiBadReplies(t *testing.T) {
	for name, body := range map[string]string{
		"not json":          `<html>`,
		"no answers":        `{"usage":{"total_input_tokens":3}}`,
		"missing question":  `{"answers":{}}`,
		"missing noul":      `{"answers":{"a":{"type":"noul","confidence":0.9}}}`,
		"noul out of range": `{"answers":{"a":{"type":"noul","noul":1.5,"confidence":0.9}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, 200, []byte(body))
			_, err := s.gemini().Classify(context.Background(), boolRequest())
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || pe.Retryable || !strings.Contains(pe.Message, geminiLabel) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestGeminiRejectsBeforeSending(t *testing.T) {
	s := newServer(t, 200, geminiFixture(t, "reply.json"))
	many := func(n int) map[string]string {
		m := make(map[string]string, n)
		for i := range n {
			m[strings.Repeat("o", i+1)] = ""
		}
		return m
	}
	withQuestions := func(qs contract.Questions) *contract.ClassifyRequest {
		return &contract.ClassifyRequest{State: json.RawMessage(`{}`), Questions: qs}
	}
	tooMany := contract.Questions{}
	for i := range geminiMaxQuestions + 1 {
		tooMany[fmt.Sprintf("q%d", i)] = &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "y", False: "n"}}
	}
	tests := []struct {
		name string
		b    func() *Gemini
		req  *contract.ClassifyRequest
		code contract.ErrorCode
		msg  string
	}{
		{"no key", func() *Gemini { b := s.gemini(); b.APIKey = ""; return b }, piRequest(), contract.ErrAuth, "no API key"},
		{"bad url", func() *Gemini { b := s.gemini(); b.BaseURL = "ftp://x"; return b }, piRequest(), contract.ErrInvalidRequest, "invalid Gemini URL"},
		{"invalid request", s.gemini, &contract.ClassifyRequest{State: json.RawMessage(`[]`)}, contract.ErrInvalidRequest, "state"},
		{
			"question id with a space", s.gemini, withQuestions(contract.Questions{"is it": &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "y", False: "n"}}}),
			contract.ErrInvalidRequest, "question ID",
		},
		{
			"question id too long", s.gemini, withQuestions(contract.Questions{strings.Repeat("x", 65): &contract.BoolQuestion{Instructions: "?", Criteria: contract.BoolCriteria{True: "y", False: "n"}}}),
			contract.ErrInvalidRequest, "question ID",
		},
		{"too many questions", s.gemini, withQuestions(tooMany), contract.ErrInvalidRequest, "at most 1000 questions"},
		{
			"too many options", s.gemini, withQuestions(contract.Questions{"c": &contract.ChoiceQuestion{Instructions: "?", Criteria: many(256)}}),
			contract.ErrInvalidRequest, "at most 255 options",
		},
		{"option with a trailing space", s.gemini, withQuestions(contract.Questions{"c": &contract.ChoiceQuestion{
			Instructions: "?", Criteria: map[string]string{"yes" + " ": "", "no": ""}, // a trailing space,
		}}), contract.ErrInvalidRequest, "leading or trailing space"},
		{"too many levels", s.gemini, withQuestions(contract.Questions{"s": &contract.ScoreQuestion{
			Instructions: "?", Criteria: strings.Split(strings.Repeat("l,", 256), ",")[:256],
		}}), contract.ErrInvalidRequest, "at most 255 levels"},
		{"pdf as image", s.gemini, func() *contract.ClassifyRequest {
			r := boolRequest()
			r.Images = []*contract.ImageBlock{{MimeType: "application/pdf", Data: "x"}}
			return r
		}(), contract.ErrInvalidRequest, "unsupported image type"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.b().Classify(context.Background(), tc.req)
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || pe.Code != tc.code || !strings.Contains(pe.Message, tc.msg) {
				t.Errorf("error %v", err)
			}
		})
	}
	if n := s.calls.Load(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

func TestGeminiExtraHeaders(t *testing.T) {
	s := newServer(t, 200, geminiFixture(t, "reply.json"))
	b := s.gemini()
	b.Headers = map[string]string{"X-Team": "larp"}
	if _, err := b.Classify(context.Background(), piRequest()); err != nil {
		t.Fatal(err)
	}
	if s.headers.Get("X-Team") != "larp" || s.headers.Get("x-goog-api-key") != "secret" {
		t.Errorf("%v", s.headers)
	}
}

func TestGeminiCancellation(t *testing.T) {
	larptest.CheckNoLeaks(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	b := &Gemini{BaseURL: srv.URL, APIKey: "k", HTTPClient: &http.Client{Transport: &http.Transport{}}}
	defer b.HTTPClient.CloseIdleConnections()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := b.Classify(ctx, boolRequest()); done <- err }()
	time.AfterFunc(50*time.Millisecond, cancel)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Classify did not return after cancellation")
	}
	if _, err := b.Classify(ctx, boolRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

func TestGeminiTimeout(t *testing.T) {
	larptest.CheckNoLeaks(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer srv.Close()
	b := &Gemini{BaseURL: srv.URL, APIKey: "k", Timeout: 50 * time.Millisecond, HTTPClient: &http.Client{Transport: &http.Transport{}}}
	defer b.HTTPClient.CloseIdleConnections()
	_, err := b.Classify(context.Background(), boolRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable || !strings.Contains(pe.Message, "timed out") {
		t.Errorf("error %v", err)
	}
}

func TestGeminiNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	_, err := (&Gemini{BaseURL: url, APIKey: "k"}).Classify(context.Background(), boolRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable {
		t.Errorf("error %v", err)
	}
}

// TestGeminiRecordedReply decodes a reply recorded from the live API (TestGeminiLive with
// LARP_GEMINI_RECORD=1, 2026-11-22) for piRequest.
func TestGeminiRecordedReply(t *testing.T) {
	s := newServer(t, 200, geminiFixture(t, "reply_live.json"))
	res, err := s.gemini().Classify(context.Background(), piRequest())
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Answers["category"].(*contract.ChoiceAnswer); c.Choice != "success" || c.Confidence < 0.99 {
		t.Errorf("category %+v", c)
	}
	if sc := res.Answers["satisfaction"].(*contract.ScoreAnswer); sc.Score < 1.8 || sc.Score > 1.9 {
		t.Errorf("satisfaction %+v", sc)
	}
	if p := res.Answers["approved"].(*contract.BoolAnswer).Probability; p < 0.89 || p > 0.9 {
		t.Errorf("approved %v", p)
	}
	if res.Usage == nil || res.Usage.InputTokens != 214 || res.Usage.OutputTokens != 0 {
		t.Errorf("usage %+v", res.Usage)
	}
}

// TestGeminiLive asks the real API one question of each type. It runs only when
// GEMINI_API_KEY is set and -short is not given. LARP_GEMINI_RECORD=1 writes the reply to
// testdata/gemini/reply_live.json.
func TestGeminiLive(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" || testing.Short() {
		t.Skip("GEMINI_API_KEY not set")
	}
	var raw []byte
	transport := &http.Transport{ForceAttemptHTTP2: true}
	defer transport.CloseIdleConnections() // the leak check runs after the tests
	rec := &http.Client{Transport: recorder{transport, &raw}}
	b := &Gemini{APIKey: key, HTTPClient: rec, Timeout: 30 * time.Second}
	res, err := b.Classify(context.Background(), piRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := piRequest().CheckAnswers(res.Answers); err != nil {
		t.Error(err)
	}
	if c := res.Answers["category"].(*contract.ChoiceAnswer); c.Choice != "success" {
		t.Errorf("category %+v", c)
	}
	if p := res.Answers["approved"].(*contract.BoolAnswer).Probability; p < 0.01 || p > 0.99 {
		t.Errorf("noul %v outside [0.01, 0.99]", p)
	}
	if res.Usage == nil || res.Usage.InputTokens == 0 || res.Usage.OutputTokens != 0 {
		t.Errorf("usage %+v", res.Usage)
	}
	if os.Getenv("LARP_GEMINI_RECORD") == "1" {
		if err := os.WriteFile("testdata/gemini/reply_live.json", raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// recorder keeps the body of the last reply.
type recorder struct {
	next http.RoundTripper
	body *[]byte
}

func (r recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	*r.body = data
	resp.Body = io.NopCloser(strings.NewReader(string(data)))
	return resp, nil
}
