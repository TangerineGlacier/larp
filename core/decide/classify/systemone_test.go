package classify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/systemone/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// piRequest is the context of pi's typesafe-system-one test.
func piRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{"text":"The deployment succeeded, thank you."}`),
		Questions: contract.Questions{
			"category": &contract.ChoiceQuestion{
				Instructions: "Classify the message", Criteria: map[string]string{"success": "Successful", "failure": "Failed"},
			},
			"satisfaction": &contract.ScoreQuestion{Instructions: "Score satisfaction", Criteria: []string{"low", "neutral", "high"}},
			"approved": &contract.BoolQuestion{
				Instructions: "Does the user approve?", Criteria: contract.BoolCriteria{True: "Approval", False: "No approval"},
			},
		},
	}
}

// server serves one canned reply and records the request.
type server struct {
	*httptest.Server
	body    []byte
	headers http.Header
	path    string
	calls   atomic.Int32
}

func newServer(t *testing.T, status int, reply []byte) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		s.body, _ = io.ReadAll(r.Body)
		s.headers = r.Header.Clone()
		s.path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(reply)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) backend() *SystemOne {
	return &SystemOne{BaseURL: s.URL + "/v1/", APIKey: "secret", Model: "jev-latest"}
}

func canonical(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return v
}

func TestSystemOneWireFormat(t *testing.T) {
	s := newServer(t, 200, fixture(t, "reply.json"))
	b := s.backend()
	b.Pricing = &contract.ModelPricing{InputPerMTok: 0.042}
	res, err := b.Classify(context.Background(), piRequest())
	if err != nil {
		t.Fatal(err)
	}
	if s.path != "/v1/systemone" {
		t.Errorf("path %q", s.path)
	}
	if got := s.headers.Get("Authorization"); got != "Bearer secret" {
		t.Errorf("authorization %q", got)
	}
	if s.headers.Get(imageOptInHeader) != "" {
		t.Error("opt-in header sent without images")
	}
	if diff := cmp.Diff(canonical(t, fixture(t, "request.json")), canonical(t, s.body)); diff != "" {
		t.Errorf("request body differs from pi's wire format (-want +got):\n%s", diff)
	}
	if res.API != SystemOneAPI || res.Provider != "typesafe" || res.Model != "jev-latest" || res.StopReason != contract.ClassifierStop {
		t.Errorf("result %+v", res)
	}
	want := contract.Answers{
		"category":     &contract.ChoiceAnswer{Choice: "success", Probabilities: map[string]float64{"success": 0.9, "failure": 0.1}, Confidence: 0.8},
		"satisfaction": &contract.ScoreAnswer{Score: 2, Confidence: 0.7},
		"approved":     &contract.BoolAnswer{Probability: 0.95},
	}
	if diff := cmp.Diff(want, res.Answers); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
	if err := piRequest().CheckAnswers(res.Answers); err != nil {
		t.Error(err)
	}
	if u := res.Usage; u == nil || u.InputTokens != 308 || u.OutputTokens != 23 || u.TotalTokens != 331 {
		t.Fatalf("usage %+v", u)
	}
	if got := res.Usage.Cost.Total; got < 0.0000129 || got > 0.0000130 {
		t.Errorf("cost %v, pi computes 0.000012936", got)
	}
	if res.Calibrated("category") != true {
		t.Error("system one answers are calibrated")
	}
}

func TestSystemOneNoUsageWhenAbsent(t *testing.T) {
	reply := `{"answers":{"a":{"type":"noul","noul":0.5}}}`
	s := newServer(t, 200, []byte(reply))
	res, err := s.backend().Classify(context.Background(), boolRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Usage != nil {
		t.Errorf("usage %+v", res.Usage)
	}
}

func boolRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{}`),
		Questions: contract.Questions{"a": &contract.BoolQuestion{
			Instructions: "?", Criteria: contract.BoolCriteria{True: "yes", False: "no"},
		}},
	}
}

func TestSystemOneOpenRouter(t *testing.T) {
	s := newServer(t, 200, fixture(t, "reply_openrouter.json"))
	b := s.backend()
	b.Model = "typesafe/jev-1.13"
	b.Provider = "openrouter"
	b.Pricing = &contract.ModelPricing{InputPerMTok: 0.042}
	res, err := b.Classify(context.Background(), piRequest())
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(s.body, &sent); err != nil || sent["model"] != "typesafe/jev-1.13" {
		t.Errorf("request %s %v", s.body, err)
	}
	if res.Provider != "openrouter" || res.Answers["approved"].(*contract.BoolAnswer).Probability != 0.95 {
		t.Errorf("result %+v", res)
	}
}

func TestSystemOneErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		code      contract.ErrorCode
		retryable bool
		contains  string
	}{
		{"auth", 401, `{"error":{"message":"bad key"}}`, contract.ErrAuth, false, "bad key"},
		{"forbidden", 403, `{"error":"no access"}`, contract.ErrAuth, false, "no access"},
		{"rate limit", 429, `{"message":"slow down"}`, contract.ErrRateLimit, true, "slow down"},
		{"overloaded", 503, ``, contract.ErrOverloaded, true, "503"},
		{"bad request", 400, `{"detail":"questions empty"}`, contract.ErrInvalidRequest, false, "questions empty"},
		{"unprocessable", 422, `plain text body`, contract.ErrInvalidRequest, false, "plain text body"},
		{"server error", 500, `oops`, contract.ErrNetwork, true, "oops"},
		{"timeout status", 408, ``, contract.ErrNetwork, true, "408"},
		{"teapot", 418, ``, contract.ErrUnknown, false, "418"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(t, tc.status, []byte(tc.body))
			res, err := s.backend().Classify(context.Background(), boolRequest())
			if res != nil {
				t.Errorf("result with error: %+v", res)
			}
			var pe *contract.ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("error %T %v", err, err)
			}
			if pe.Code != tc.code || pe.Retryable != tc.retryable || pe.Status != tc.status || !strings.Contains(pe.Message, tc.contains) {
				t.Errorf("got %+v", pe)
			}
		})
	}
}

func TestSystemOneLongErrorBodyIsCut(t *testing.T) {
	s := newServer(t, 500, []byte(strings.Repeat("é", 500)))
	_, err := s.backend().Classify(context.Background(), boolRequest())
	if err == nil || len(err.Error()) > 400 || !strings.HasSuffix(strings.SplitN(err.Error(), " (", 2)[0], "…") {
		t.Errorf("%v", err)
	}
}

func TestSystemOneBadReplies(t *testing.T) {
	replies := map[string]string{
		"not json":          `<html>`,
		"no answers":        `{"usage":{}}`,
		"missing question":  `{"answers":{}}`,
		"wrong type":        `{"answers":{"a":{"type":"bool","probability":0.5}}}`,
		"missing noul":      `{"answers":{"a":{"type":"noul"}}}`,
		"noul out of range": `{"answers":{"a":{"type":"noul","noul":1.5}}}`,
		"answer not object": `{"answers":{"a":3}}`,
	}
	for name, body := range replies {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, 200, []byte(body))
			_, err := s.backend().Classify(context.Background(), boolRequest())
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || pe.Retryable {
				t.Errorf("error %v", err)
			}
		})
	}
	t.Run("choice and score", func(t *testing.T) {
		req := &contract.ClassifyRequest{State: json.RawMessage(`{}`), Questions: contract.Questions{
			"c": &contract.ChoiceQuestion{Instructions: "?", Criteria: map[string]string{"x": "", "y": ""}},
			"s": &contract.ScoreQuestion{Instructions: "?", Criteria: []string{"lo", "hi"}},
		}}
		for name, body := range map[string]string{
			"choice not an option":   `{"answers":{"c":{"type":"choice","choice":"z","probabilities":{"x":1},"confidence":1},"s":{"type":"score","score":1,"confidence":1}}}`,
			"choice no probs":        `{"answers":{"c":{"type":"choice","choice":"x","confidence":1},"s":{"type":"score","score":1,"confidence":1}}}`,
			"choice no confidence":   `{"answers":{"c":{"type":"choice","choice":"x","probabilities":{"x":1}},"s":{"type":"score","score":1,"confidence":1}}}`,
			"score no confidence":    `{"answers":{"c":{"type":"choice","choice":"x","probabilities":{"x":1},"confidence":1},"s":{"type":"score","score":1}}}`,
			"score off the scale":    `{"answers":{"c":{"type":"choice","choice":"x","probabilities":{"x":1},"confidence":1},"s":{"type":"score","score":2,"confidence":1}}}`,
			"score wrong type":       `{"answers":{"c":{"type":"choice","choice":"x","probabilities":{"x":1},"confidence":1},"s":{"type":"choice"}}}`,
			"choice missing choice":  `{"answers":{"c":{"type":"choice"},"s":{"type":"score","score":1,"confidence":1}}}`,
			"unknown option in prob": `{"answers":{"c":{"type":"choice","choice":"x","probabilities":{"q":1},"confidence":1},"s":{"type":"score","score":1,"confidence":1}}}`,
		} {
			s := newServer(t, 200, []byte(body))
			if _, err := s.backend().Classify(context.Background(), req); err == nil {
				t.Errorf("%s: no error", name)
			}
		}
	})
	t.Run("float noise is snapped", func(t *testing.T) {
		s := newServer(t, 200, []byte(`{"answers":{"a":{"type":"noul","noul":1.0000000001}}}`))
		res, err := s.backend().Classify(context.Background(), boolRequest())
		if err != nil || res.Answers["a"].(*contract.BoolAnswer).Probability != 1 {
			t.Errorf("%+v %v", res, err)
		}
	})
}

func TestSystemOneRejectsBeforeSending(t *testing.T) {
	s := newServer(t, 200, fixture(t, "reply.json"))
	png := &contract.ImageBlock{MimeType: "image/png", Data: "cG5n"}
	webp := &contract.ImageBlock{MimeType: "image/webp", Data: "d2VicA=="}
	withImages := func(imgs ...*contract.ImageBlock) *contract.ClassifyRequest {
		r := piRequest()
		r.Images = imgs
		return r
	}
	tests := []struct {
		name string
		b    func() *SystemOne
		req  *contract.ClassifyRequest
		code contract.ErrorCode
	}{
		{"no key", func() *SystemOne { b := s.backend(); b.APIKey = ""; return b }, piRequest(), contract.ErrAuth},
		{"no url", func() *SystemOne { b := s.backend(); b.BaseURL = ""; return b }, piRequest(), contract.ErrInvalidRequest},
		{"bad url", func() *SystemOne { b := s.backend(); b.BaseURL = "ftp://x"; return b }, piRequest(), contract.ErrInvalidRequest},
		{"invalid request", s.backend, &contract.ClassifyRequest{State: json.RawMessage(`[]`)}, contract.ErrInvalidRequest},
		{"text-only model", s.backend, withImages(png), contract.ErrInvalidRequest},
		{"webp as asset", func() *SystemOne { b := s.backend(); b.SupportsImages = true; return b }, withImages(webp), contract.ErrInvalidRequest},
		{"five images in list", func() *SystemOne {
			b := s.backend()
			b.SupportsImages, b.ImageInput = true, ImagesAsList
			return b
		}, withImages(png, png, png, png, png), contract.ErrInvalidRequest},
		{"gif in list", func() *SystemOne {
			b := s.backend()
			b.SupportsImages, b.ImageInput = true, ImagesAsList
			return b
		}, withImages(&contract.ImageBlock{MimeType: "image/gif"}), contract.ErrInvalidRequest},
		{"unknown form", func() *SystemOne {
			b := s.backend()
			b.SupportsImages, b.ImageInput = true, "tiles"
			return b
		}, withImages(png), contract.ErrInvalidRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.b().Classify(context.Background(), tc.req)
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || pe.Code != tc.code {
				t.Errorf("error %v", err)
			}
		})
	}
	if n := s.calls.Load(); n != 0 {
		t.Errorf("%d requests were sent", n)
	}
}

func TestSystemOneImages(t *testing.T) {
	png := &contract.ImageBlock{MimeType: "image/png", Data: "cG5n"}
	jpg := &contract.ImageBlock{MimeType: "image/jpeg", Data: "anBlZw=="}
	webp := &contract.ImageBlock{MimeType: "image/webp", Data: "d2VicA=="}
	run := func(t *testing.T, mutate func(*SystemOne), imgs ...*contract.ImageBlock) (map[string]any, http.Header) {
		t.Helper()
		s := newServer(t, 200, fixture(t, "reply.json"))
		b := s.backend()
		b.SupportsImages = true
		mutate(b)
		req := piRequest()
		req.Images = imgs
		if _, err := b.Classify(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(s.body, &body); err != nil {
			t.Fatal(err)
		}
		return body, s.headers
	}
	state := map[string]any{"text": "The deployment succeeded, thank you."}

	t.Run("assets with the opt-in header", func(t *testing.T) {
		body, headers := run(t, func(*SystemOne) {}, png, jpg)
		wantState := []any{"<image-1>", "<image-2>", state}
		wantAssets := map[string]any{
			"<image-1>": map[string]any{"type": "image", "format": "png", "data_base64": "cG5n"},
			"<image-2>": map[string]any{"type": "image", "format": "jpeg", "data_base64": "anBlZw=="},
		}
		if diff := cmp.Diff(wantState, body["state"]); diff != "" {
			t.Error(diff)
		}
		if diff := cmp.Diff(wantAssets, body["assets"]); diff != "" {
			t.Error(diff)
		}
		if headers.Get(imageOptInHeader) != "true" {
			t.Error("no opt-in header")
		}
	})
	t.Run("OpenRouter image_url parts, no header", func(t *testing.T) {
		body, headers := run(t, func(b *SystemOne) { b.Provider = "openrouter" }, png)
		part := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,cG5n"}}
		if diff := cmp.Diff([]any{part, state}, body["state"]); diff != "" {
			t.Error(diff)
		}
		if _, ok := body["assets"]; ok || headers.Get(imageOptInHeader) != "" {
			t.Errorf("assets %v header %q", body["assets"], headers.Get(imageOptInHeader))
		}
	})
	t.Run("OpenRouter by host", func(t *testing.T) {
		b := &SystemOne{BaseURL: "https://openrouter.ai/api/v1"}
		if !b.isOpenRouter() {
			t.Error("host not detected")
		}
	})
	t.Run("images list", func(t *testing.T) {
		body, headers := run(t, func(b *SystemOne) { b.ImageInput = ImagesAsList }, png, webp)
		want := []any{"data:image/png;base64,cG5n", "data:image/webp;base64,d2VicA=="}
		if diff := cmp.Diff(want, body["images"]); diff != "" {
			t.Error(diff)
		}
		if diff := cmp.Diff(state, body["state"]); diff != "" {
			t.Error(diff)
		}
		if headers.Get(imageOptInHeader) != "" {
			t.Error("opt-in header sent for the list form")
		}
	})
	t.Run("no images, plain state", func(t *testing.T) {
		body, _ := run(t, func(*SystemOne) {})
		if _, ok := body["assets"]; ok {
			t.Error("assets sent")
		}
		if diff := cmp.Diff(state, body["state"]); diff != "" {
			t.Error(diff)
		}
	})
}

func TestSystemOneExtraHeaders(t *testing.T) {
	s := newServer(t, 200, fixture(t, "reply.json"))
	b := s.backend()
	b.Headers = map[string]string{"X-Team": "larp", "Authorization": "Bearer override"}
	if _, err := b.Classify(context.Background(), piRequest()); err != nil {
		t.Fatal(err)
	}
	if s.headers.Get("X-Team") != "larp" || s.headers.Get("Authorization") != "Bearer override" {
		t.Errorf("%v", s.headers)
	}
}

func TestSystemOneCancellation(t *testing.T) {
	larptest.CheckNoLeaks(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server notices a closed connection only after the body is read
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	b := &SystemOne{BaseURL: srv.URL, APIKey: "k", Model: "m", HTTPClient: &http.Client{Transport: &http.Transport{}}}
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
	// Already cancelled: no request at all.
	if _, err := b.Classify(ctx, boolRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

func TestSystemOneTimeout(t *testing.T) {
	larptest.CheckNoLeaks(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer srv.Close()
	b := &SystemOne{
		BaseURL: srv.URL, APIKey: "k", Model: "m", Timeout: 50 * time.Millisecond,
		HTTPClient: &http.Client{Transport: &http.Transport{}},
	}
	defer b.HTTPClient.CloseIdleConnections()
	_, err := b.Classify(context.Background(), boolRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable || !strings.Contains(pe.Message, "timed out") {
		t.Errorf("error %v", err)
	}
}

func TestSystemOneNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	b := &SystemOne{BaseURL: url, APIKey: "k", Model: "m"}
	_, err := b.Classify(context.Background(), boolRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork || !pe.Retryable {
		t.Errorf("error %v", err)
	}
}
