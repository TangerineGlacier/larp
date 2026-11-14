package larptest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

func encodeAll(ch <-chan contract.ProviderEvent) []string {
	var out []string
	for e := range ch {
		b, _ := contract.MarshalProviderEvent(e)
		out = append(out, string(b))
	}
	return out
}

func TestRecordReplays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rec.json")
	inner := NewMockProvider(
		Turn().Thinking("hmm", "sig").Text("Reading.").ToolCallID("c1", "read", `{"path":"a.go"}`).Usage(100, 10).Build(),
		Turn().Text("Done.").Build(),
		Turn().Error(contract.ErrOverloaded, "busy").Build(),
	)
	rec := Record(inner, path)
	secret := &contract.Request{
		Messages: contract.Messages{
			&contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: "SECRET-SYSTEM"}}},
			&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "SECRET-PROMPT"}}},
		},
		Metadata: json.RawMessage(`{"apiKey":"sk-SECRET"}`),
	}
	var live [][]string
	for range 3 {
		live = append(live, encodeAll(rec.Stream(context.Background(), secret)))
	}
	if err := rec.Wait(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rec.Info(), inner.Info()) {
		t.Error("Info not passed through")
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "SECRET") {
		t.Fatalf("request content leaked into the recording:\n%s", data)
	}
	replay, err := LoadScript(path)
	if err != nil {
		t.Fatalf("recording does not load: %v\n%s", err, data)
	}
	if !reflect.DeepEqual(replay.Info(), inner.Info()) {
		t.Errorf("model %+v", replay.Info())
	}
	for i := range 3 {
		got := encodeAll(replay.Stream(context.Background(), &contract.Request{}))
		if strings.Join(got, "\n") != strings.Join(live[i], "\n") {
			t.Errorf("turn %d replays differently:\n%s\nwant\n%s", i+1, strings.Join(got, "\n"), strings.Join(live[i], "\n"))
		}
	}
}

func TestRecordCancelledAndNilStreams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rec.json")
	inner := NewMockProvider(Turn().Text("a long answer that is cut").Chunk(1).Build(), TurnScript{NilChannel: true})
	rec := Record(inner, path)
	ctx, cancel := context.WithCancel(context.Background())
	ch := rec.Stream(ctx, &contract.Request{})
	<-ch
	<-ch
	cancel()
	for range ch {
	}
	for range rec.Stream(context.Background(), &contract.Request{}) {
	}
	if err := rec.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadScript(path); err != nil {
		t.Fatal(err)
	}
	bad := Record(NewMockProvider(Turn().Text("x").Build()), filepath.Join(t.TempDir(), "missing", "rec.json"))
	for range bad.Stream(context.Background(), &contract.Request{}) {
	}
	if err := bad.Wait(); err == nil {
		t.Error("write error not reported")
	}
}
