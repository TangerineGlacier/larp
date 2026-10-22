package larptest

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func TestFixtureNames(t *testing.T) {
	want := []string{"abort_mid_tool", "bash_streaming", "parallel_tools", "provider_error", "text_reply"}
	if got := FixtureNames(); !slices.Equal(got, want) {
		t.Fatalf("FixtureNames() = %v, want %v", got, want)
	}
}

func TestFixtureStreamsRoundTripByteForByte(t *testing.T) {
	for _, name := range FixtureNames() {
		t.Run(name, func(t *testing.T) {
			data, err := FixtureStreamJSONL(name)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
			events := FixtureStream(name)
			if len(events) != len(lines) {
				t.Fatalf("%d events for %d lines", len(events), len(lines))
			}
			for i, e := range events {
				got, err := json.Marshal(e)
				if err != nil {
					t.Fatalf("line %d: marshal: %v", i+1, err)
				}
				if !bytes.Equal(got, lines[i]) {
					t.Errorf("line %d changed in round trip\n got: %s\nwant: %s", i+1, got, lines[i])
				}
			}
		})
	}
}

func TestFixtureStreamsSatisfyOrdering(t *testing.T) {
	for _, name := range FixtureNames() {
		if err := CheckEventOrder(FixtureStream(name)); err != nil {
			t.Errorf("%s:\n%v", name, err)
		}
	}
}

func TestFixtureStreamsCoverEveryCommonEventType(t *testing.T) {
	seen := map[contract.EventType]bool{}
	for _, name := range FixtureNames() {
		for _, e := range FixtureStream(name) {
			seen[e.Type()] = true
		}
	}
	// Compaction events need a long session; they are covered by contract tests instead.
	for _, typ := range []contract.EventType{
		contract.EventAgentStart, contract.EventTurnStart, contract.EventMessageStart, contract.EventTextDelta,
		contract.EventThinkingDelta, contract.EventToolCallStart, contract.EventToolCallArgsDelta,
		contract.EventToolCallEnd, contract.EventMessageEnd, contract.EventToolExecutionStart,
		contract.EventToolExecutionUpdate, contract.EventToolExecutionEnd, contract.EventUsage,
		contract.EventTurnEnd, contract.EventProviderRetry, contract.EventQueueUpdate, contract.EventError,
		contract.EventAgentEnd,
	} {
		if !seen[typ] {
			t.Errorf("no fixture stream contains %s", typ)
		}
	}
}

func TestFixtureErrors(t *testing.T) {
	if _, err := FixtureStreamJSONL("nope"); err == nil || !strings.Contains(err.Error(), "unknown fixture") {
		t.Errorf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("FixtureStream did not panic on an unknown name")
		}
	}()
	FixtureStream("nope")
}

func TestDecodeEventLines(t *testing.T) {
	events, err := DecodeEventLines([]byte("\n{\"type\":\"turn_start\",\"seq\":1,\"ts\":2,\"runId\":\"r\",\"turn\":1}\n\n"))
	if err != nil || len(events) != 1 || events[0].Type() != contract.EventTurnStart {
		t.Fatalf("got %v, %v", events, err)
	}
	if _, err := DecodeEventLines([]byte("{\"type\":\"turn_start\"}\n{\"type\":\"nope\"}\n")); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("err = %v, want line 2", err)
	}
	if _, err := DecodeEventLines(bytes.Repeat([]byte("x"), 17*1024*1024)); err == nil {
		t.Error("accepted a 17 MB line")
	}
}
