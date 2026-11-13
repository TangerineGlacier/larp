// Command bifrost-m0 is the throwaway Bifrost spike (PLAN M0, CORE-078). It checks four behaviours
// through Bifrost's chat streaming API with the Anthropic provider:
//
//  1. a streamed reply with thinking (and its signature) and a tool call,
//  2. a second turn that replays the signed thinking block with the tool result,
//  3. cancelling a stream midway,
//  4. that the first three report usage.
//
// Without ANTHROPIC_API_KEY it runs against a built-in fake of Anthropic's Messages API (and checks
// what Bifrost sent it); with the key it calls the real API. It is not part of the larp workspace.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/schemas"
)

type account struct {
	key, baseURL string
}

func (a account) GetConfiguredProviders() ([]schemas.ModelProvider, error) {
	return []schemas.ModelProvider{schemas.Anthropic}, nil
}

func (a account) GetKeysForProvider(context.Context, schemas.ModelProvider) ([]schemas.Key, error) {
	return []schemas.Key{{ID: "spike", Value: *schemas.NewSecretVar(a.key), Models: schemas.WhiteList{"*"}, Weight: 1}}, nil
}

func (a account) GetConfigForProvider(schemas.ModelProvider) (*schemas.ProviderConfig, error) {
	return &schemas.ProviderConfig{
		NetworkConfig: schemas.NetworkConfig{
			BaseURL: a.baseURL, DefaultRequestTimeoutInSeconds: 120, MaxRetries: 0,
		},
		ConcurrencyAndBufferSize: schemas.ConcurrencyAndBufferSize{Concurrency: 4, BufferSize: 16},
	}, nil
}

// turn is what one streamed reply assembled to.
type turn struct {
	text, thinking, signature string
	toolID, toolName, toolArgs string
	finish                     string
	usage                      *schemas.BifrostLLMUsage
	chunks                     int
	err                        string
}

func main() {
	model := flag.String("model", "claude-sonnet-5-5", "Anthropic model")
	flag.Parse()
	key := os.Getenv("ANTHROPIC_API_KEY")
	var fake *fakeServer
	baseURL := ""
	if key == "" {
		fake = newFake()
		defer fake.Close()
		key, baseURL = "sk-fake", fake.URL
		fmt.Println("mode: fake Anthropic server (set ANTHROPIC_API_KEY for the real API)")
	} else {
		fmt.Println("mode: real Anthropic API, model", *model)
	}

	client, err := bifrost.Init(context.Background(), schemas.BifrostConfig{Account: account{key, baseURL}})
	if err != nil {
		fail("init: %v", err)
	}
	defer client.Shutdown()

	tool := schemas.ChatTool{Type: schemas.ChatToolTypeFunction, Function: &schemas.ChatToolFunction{
		Name: "get_weather", Description: schemas.Ptr("Current weather for a city."),
		Parameters: &schemas.ToolFunctionParameters{
			Type:       "object",
			Properties: schemas.NewOrderedMapFromPairs(schemas.KV("city", map[string]any{"type": "string"})),
			Required:   []string{"city"},
		},
	}}
	params := &schemas.ChatParameters{
		MaxCompletionTokens: schemas.Ptr(4096),
		Reasoning:           &schemas.ChatReasoning{MaxTokens: schemas.Ptr(2048)},
		Tools:               []schemas.ChatTool{tool},
	}
	user := schemas.ChatMessage{Role: schemas.ChatMessageRoleUser, Content: &schemas.ChatMessageContent{
		ContentStr: schemas.Ptr("What is the weather in Singapore? Use the tool."),
	}}

	// 1. Thinking with a signature, and a tool call.
	t1 := stream(client, context.Background(), *model, []schemas.ChatMessage{user}, params, 0)
	report("1 thinking + tool call", t1)
	check(t1.err == "", "turn 1 failed: %s", t1.err)
	check(t1.thinking != "" && t1.signature != "", "turn 1 has no signed thinking")
	check(t1.toolID != "" && t1.toolName == "get_weather" && json.Valid([]byte(t1.toolArgs)), "turn 1 has no complete tool call")

	// 2. Replay the signed thinking with the tool call and its result.
	asst := schemas.ChatMessage{Role: schemas.ChatMessageRoleAssistant, ChatAssistantMessage: &schemas.ChatAssistantMessage{
		ReasoningDetails: []schemas.ChatReasoningDetails{{
			Index: 0, Type: schemas.BifrostReasoningDetailsTypeText, Text: schemas.Ptr(t1.thinking), Signature: schemas.Ptr(t1.signature),
		}},
		ToolCalls: []schemas.ChatAssistantMessageToolCall{{
			Index: 0, Type: schemas.Ptr("function"), ID: schemas.Ptr(t1.toolID),
			Function: schemas.ChatAssistantMessageToolCallFunction{Name: schemas.Ptr(t1.toolName), Arguments: t1.toolArgs},
		}},
	}}
	result := schemas.ChatMessage{
		Role:            schemas.ChatMessageRoleTool,
		Content:         &schemas.ChatMessageContent{ContentStr: schemas.Ptr("31°C, humid, thunderstorms after 3pm")},
		ChatToolMessage: &schemas.ChatToolMessage{ToolCallID: schemas.Ptr(t1.toolID)},
	}
	t2 := stream(client, context.Background(), *model, []schemas.ChatMessage{user, asst, result}, params, 0)
	report("2 replay signed thinking", t2)
	check(t2.err == "", "turn 2 failed: %s", t2.err)
	check(t2.text != "", "turn 2 has no answer")
	if fake != nil {
		got := fake.replayed()
		check(got.thinking == t1.thinking && got.signature == t1.signature,
			"Bifrost did not send the thinking block back as Anthropic expects: %+v", got)
		fmt.Printf("   fake server saw the replayed thinking block with signature %q\n", got.signature)
	}

	// 3. Cancel midway.
	long := schemas.ChatMessage{Role: schemas.ChatMessageRoleUser, Content: &schemas.ChatMessageContent{
		ContentStr: schemas.Ptr("Count from 1 to 400, one number per line."),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	t3 := stream(client, ctx, *model, []schemas.ChatMessage{long}, &schemas.ChatParameters{MaxCompletionTokens: schemas.Ptr(4096)}, 3, cancel)
	took := time.Since(start)
	report("3 cancel after 3 chunks", t3)
	check(t3.finish != "end_turn" && t3.finish != "stop", "the cancelled stream finished normally")
	fmt.Printf("   stream closed %s after the request started\n", took.Round(time.Millisecond))
	if fake != nil {
		select {
		case <-fake.disconnected:
			fmt.Println("   fake server saw the client disconnect")
		case <-time.After(5 * time.Second):
			fail("the fake server never saw the client disconnect")
		}
	}

	// 4. Usage.
	check(t1.usage != nil && t1.usage.PromptTokens > 0 && t1.usage.CompletionTokens > 0, "turn 1 reported no usage")
	check(t2.usage != nil && t2.usage.PromptTokens > 0, "turn 2 reported no usage")
	fmt.Println("all four behaviours work")
}

// stream runs one streamed chat request and assembles it. With stopAfter > 0 it calls cancel after
// that many chunks and keeps draining until Bifrost closes the channel.
func stream(c *bifrost.Bifrost, parent context.Context, model string, msgs []schemas.ChatMessage, params *schemas.ChatParameters, stopAfter int, cancel ...context.CancelFunc) turn {
	ctx := schemas.NewBifrostContext(parent, schemas.NoDeadline)
	ch, berr := c.ChatCompletionStreamRequest(ctx, &schemas.BifrostChatRequest{
		Provider: schemas.Anthropic, Model: model, Input: msgs, Params: params,
	})
	var t turn
	if berr != nil {
		t.err = errText(berr)
		return t
	}
	for chunk := range ch {
		t.chunks++
		if stopAfter > 0 && t.chunks == stopAfter && len(cancel) > 0 {
			cancel[0]()
		}
		if chunk.BifrostError != nil {
			t.err = errText(chunk.BifrostError)
			continue
		}
		r := chunk.BifrostChatResponse
		if r == nil {
			continue
		}
		if r.Usage != nil {
			t.usage = r.Usage
		}
		for _, choice := range r.Choices {
			if choice.FinishReason != nil {
				t.finish = *choice.FinishReason
			}
			if choice.ChatStreamResponseChoice == nil || choice.Delta == nil {
				continue
			}
			d := choice.Delta
			if d.Content != nil {
				t.text += *d.Content
			}
			if d.Reasoning != nil && len(d.ReasoningDetails) == 0 {
				t.thinking += *d.Reasoning
			}
			for _, rd := range d.ReasoningDetails {
				if rd.Text != nil {
					t.thinking += *rd.Text
				}
				if rd.Signature != nil {
					t.signature += *rd.Signature
				}
			}
			for _, tc := range d.ToolCalls {
				if tc.ID != nil {
					t.toolID = *tc.ID
				}
				if tc.Function.Name != nil {
					t.toolName = *tc.Function.Name
				}
				t.toolArgs += tc.Function.Arguments
			}
		}
	}
	return t
}

func errText(e *schemas.BifrostError) string {
	parts := []string{}
	if e.StatusCode != nil {
		parts = append(parts, fmt.Sprintf("status %d", *e.StatusCode))
	}
	if e.Error != nil {
		if e.Error.Type != nil {
			parts = append(parts, *e.Error.Type)
		}
		parts = append(parts, e.Error.Message)
		if e.Error.Error != nil && !errors.Is(e.Error.Error, context.Canceled) {
			parts = append(parts, e.Error.Error.Error())
		}
	}
	return strings.Join(parts, ": ")
}

func report(name string, t turn) {
	u := "none"
	if t.usage != nil {
		u = fmt.Sprintf("in %d, out %d", t.usage.PromptTokens, t.usage.CompletionTokens)
	}
	fmt.Printf("%s: %d chunks, finish %q, thinking %d chars (signature %d chars), tool %s(%s), text %d chars, usage %s",
		name, t.chunks, t.finish, len(t.thinking), len(t.signature), t.toolName, t.toolArgs, len(t.text), u)
	if t.err != "" {
		fmt.Printf(", error %q", t.err)
	}
	fmt.Println()
}

func check(ok bool, format string, args ...any) {
	if !ok {
		fail(format, args...)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}
