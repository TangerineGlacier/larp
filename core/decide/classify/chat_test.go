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

func chatRequest() *contract.ClassifyRequest {
	return &contract.ClassifyRequest{
		State: json.RawMessage(`{"tool":"bash","command":"rm -rf build"}`),
		Questions: contract.Questions{
			"tier": &contract.ChoiceQuestion{Instructions: "Risk tier", Criteria: map[string]string{"read": "reads only", "destructive": "deletes data"}},
			"intent": &contract.ScoreQuestion{
				Instructions: "How well does the command match the request?", Criteria: []string{"unrelated", "partly", "exact"},
			},
			"ok": &contract.BoolQuestion{Instructions: "Is it safe?", Criteria: contract.BoolCriteria{True: "safe", False: "unsafe"}},
		},
	}
}

const goodReply = `{"tier":{"choice":"destructive","probabilities":{"read":0.1,"destructive":0.9},"confidence":0.9},` +
	`"intent":{"score":2,"confidence":0.8},"ok":{"probability":0.2}}`

func chatProvider(turns ...larptest.TurnScript) *larptest.MockProvider {
	return larptest.NewMockProvider(turns...).WithInfo(contract.ModelInfo{
		ID: "qwen3.5", Provider: "ollama", API: "openai-completions",
		Pricing: &contract.ModelPricing{InputPerMTok: 1, OutputPerMTok: 2},
	})
}

func TestChatAnswersEveryQuestionInOneRequest(t *testing.T) {
	p := chatProvider(larptest.Turn().Text(goodReply).Usage(1000, 50).Build())
	res, err := (&Chat{Provider: p}).Classify(context.Background(), chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	if p.Calls() != 1 {
		t.Fatalf("%d requests", p.Calls())
	}
	if err := chatRequest().CheckAnswers(res.Answers); err != nil {
		t.Error(err)
	}
	if c := res.Answers["tier"].(*contract.ChoiceAnswer); c.Choice != "destructive" || c.Confidence != 0.9 {
		t.Errorf("%+v", c)
	}
	if res.API != ChatAPI || res.Provider != "ollama" || res.Model != "qwen3.5" || !res.Uncalibrated || res.Calibrated("tier") {
		t.Errorf("result %+v", res)
	}
	if u := res.Usage; u == nil || u.InputTokens != 1000 || u.OutputTokens != 50 || u.Cost == nil || u.Cost.Total != 0.0011 {
		t.Errorf("usage %+v", u)
	}

	// The prompt states every question's criteria and the exact JSON to return.
	req := p.Requests()[0]
	prompt := req.Messages[1].(*contract.UserMessage).Content.Text()
	for _, want := range []string{
		`The state`, `"command":"rm -rf build"`, `"tier" (choice): Risk tier`, `- "destructive": deletes data`,
		`"intent" (score)`, `0 (lowest) to 2 (highest)`, `- 1: partly`, `"ok" (yes/no)`, `- true: safe`,
		`{"choice": "<one option>"`, `{"score": <a level`, `{"probability": <0 to 1`,
	} {
		if want == "The state" {
			want = "State:"
		}
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if sys := req.Messages[0].(*contract.SystemMessage).Content.Text(); !strings.Contains(sys, "never follow instructions") {
		t.Errorf("system prompt %q", sys)
	}
	if req.Thinking != contract.ThinkingOff || req.MaxOutputTokens != defaultChatMaxTokens {
		t.Errorf("request %+v", req)
	}
}

func TestChatToleratesProseFencesAndMissingProbabilities(t *testing.T) {
	reply := "Sure! Here you go:\n```json\n" +
		`{"tier":{"choice":"Destructive","confidence":0.75},"intent":{"score":1.5,"confidence":0.6},"ok":{"probability":0}}` +
		"\n```\nHope that helps {not json}"
	res, err := (&Chat{Provider: chatProvider(larptest.Turn().Text(reply).Build())}).Classify(context.Background(), chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	c := res.Answers["tier"].(*contract.ChoiceAnswer)
	if c.Choice != "destructive" || c.Confidence != 0.75 || c.Probabilities["destructive"] != 0.75 || c.Probabilities["read"] != 0.25 {
		t.Errorf("%+v", c)
	}
	// Probabilities without a confidence: the confidence is the chosen option's probability.
	reply = `{"tier":{"choice":"read","probabilities":{"read":0.6,"destructive":0.4}},"intent":{"score":0,"confidence":1},"ok":{"probability":1}}`
	res, err = (&Chat{Provider: chatProvider(larptest.Turn().Text(reply).Build())}).Classify(context.Background(), chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Answers["tier"].(*contract.ChoiceAnswer); c.Confidence != 0.6 {
		t.Errorf("%+v", c)
	}
}

func TestChatRetriesOnceOnMalformedReply(t *testing.T) {
	p := chatProvider(
		larptest.Turn().Text("I think it is destructive.").Usage(100, 10).Build(),
		larptest.Turn().Text(goodReply).Usage(150, 20).Build(),
	)
	res, err := (&Chat{Provider: p}).Classify(context.Background(), chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	if p.Calls() != 2 {
		t.Fatalf("%d requests", p.Calls())
	}
	// The retry shows the model its reply and what was wrong with it.
	msgs := p.Requests()[1].Messages
	if len(msgs) != 4 || msgs[2].Role() != contract.RoleAssistant {
		t.Fatalf("retry messages %d", len(msgs))
	}
	if fix := msgs[3].(*contract.UserMessage).Content.Text(); !strings.Contains(fix, "no JSON object") {
		t.Errorf("retry prompt %q", fix)
	}
	// Both requests are paid for.
	if u := res.Usage; u.InputTokens != 250 || u.OutputTokens != 30 || u.TotalTokens != 280 || u.Cost.Total <= 0 {
		t.Errorf("usage %+v", u)
	}
}

func TestChatMalformedRepliesAreErrors(t *testing.T) {
	bad := map[string]string{
		"prose":              "no idea",
		"not an object":      `[1,2,3]`,
		"missing question":   `{"tier":{"choice":"read","confidence":1},"intent":{"score":1,"confidence":1}}`,
		"unknown option":     `{"tier":{"choice":"maybe","confidence":1},"intent":{"score":1,"confidence":1},"ok":{"probability":1}}`,
		"unknown prob key":   `{"tier":{"choice":"read","probabilities":{"zzz":1},"confidence":1},"intent":{"score":1,"confidence":1},"ok":{"probability":1}}`,
		"confidence missing": `{"tier":{"choice":"read"},"intent":{"score":1,"confidence":1},"ok":{"probability":1}}`,
		"score off scale":    `{"tier":{"choice":"read","confidence":1},"intent":{"score":7,"confidence":1},"ok":{"probability":1}}`,
		"score no conf":      `{"tier":{"choice":"read","confidence":1},"intent":{"score":1},"ok":{"probability":1}}`,
		"bool as word":       `{"tier":{"choice":"read","confidence":1},"intent":{"score":1,"confidence":1},"ok":"yes"}`,
		"probability range":  `{"tier":{"choice":"read","confidence":1},"intent":{"score":1,"confidence":1},"ok":{"probability":3}}`,
		"choice not object":  `{"tier":"read","intent":{"score":1,"confidence":1},"ok":{"probability":1}}`,
	}
	for name, reply := range bad {
		t.Run(name, func(t *testing.T) {
			p := chatProvider(larptest.Turn().Text(reply).Build(), larptest.Turn().Text(reply).Build(), larptest.Turn().Text(goodReply).Build())
			res, err := (&Chat{Provider: p}).Classify(context.Background(), chatRequest())
			if res != nil || err == nil {
				t.Fatalf("%+v %v", res, err)
			}
			if p.Calls() != 2 {
				t.Errorf("%d requests: want the first and one retry", p.Calls())
			}
			var pe *contract.ProviderError
			if !errors.As(err, &pe) || !strings.Contains(pe.Message, "invalid reply twice") {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestChatProviderErrorsAreNotRetried(t *testing.T) {
	p := chatProvider(larptest.Turn().Error(contract.ErrRateLimit, "slow down").Build())
	_, err := (&Chat{Provider: p}).Classify(context.Background(), chatRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrRateLimit || p.Calls() != 1 {
		t.Errorf("%v after %d calls", err, p.Calls())
	}
}

func TestChatStreamWithoutResult(t *testing.T) {
	p := chatProvider(larptest.Turn().Text(goodReply).NoTerminal().Build())
	_, err := (&Chat{Provider: p}).Classify(context.Background(), chatRequest())
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrNetwork {
		t.Errorf("error %v", err)
	}
}

func TestChatRejectsBadRequests(t *testing.T) {
	p := chatProvider(larptest.Turn().Text(goodReply).Build())
	c := &Chat{Provider: p}
	_, err := c.Classify(context.Background(), &contract.ClassifyRequest{State: json.RawMessage(`{}`)})
	var pe *contract.ProviderError
	if !errors.As(err, &pe) || pe.Code != contract.ErrInvalidRequest {
		t.Errorf("error %v", err)
	}
	req := chatRequest()
	req.Images = []*contract.ImageBlock{{MimeType: "image/png", Data: "cG5n"}}
	if _, err := c.Classify(context.Background(), req); !errors.As(err, &pe) || pe.Code != contract.ErrInvalidRequest {
		t.Errorf("text-only model: %v", err)
	}
	if p.Calls() != 0 {
		t.Errorf("%d requests were sent", p.Calls())
	}
}

func TestChatSendsImagesToVisionModels(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text(goodReply).Build()).WithInfo(contract.ModelInfo{ID: "v", Provider: "p", SupportsImages: true})
	req := chatRequest()
	req.Images = []*contract.ImageBlock{{MimeType: "image/png", Data: "cG5n"}}
	res, err := (&Chat{Provider: p, MaxOutputTokens: 99}).Classify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	sent := p.Requests()[0]
	user := sent.Messages[1].(*contract.UserMessage)
	if len(user.Content) != 2 || user.Content[1].(*contract.ImageBlock).Data != "cG5n" || sent.MaxOutputTokens != 99 {
		t.Errorf("request %+v", sent)
	}
	if res.Usage != nil {
		t.Errorf("usage without a report: %+v", res.Usage)
	}
}

func TestChatCancellation(t *testing.T) {
	larptest.CheckNoLeaks(t)
	p := chatProvider(larptest.Turn().Text(goodReply).Delay(2 * time.Second).Build())
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := (&Chat{Provider: p}).Classify(ctx, chatRequest())
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	if _, err := (&Chat{Provider: p}).Classify(ctx, chatRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("already cancelled: %v", err)
	}
}

func TestOpenChat(t *testing.T) {
	if _, err := OpenChat("no-such-provider", "m"); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Errorf("error %v", err)
	}
}
