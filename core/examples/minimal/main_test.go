package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestScenariosRunToCompletion(t *testing.T) {
	for _, name := range scenarioNames() {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if err := run(context.Background(), []string{"-scenario", name}, &out, &errOut); err != nil {
				t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
			}
			want := string(scenarios[name].want)
			if want == "" {
				want = "completed"
			}
			if !strings.Contains(out.String(), "agent_end") || !strings.Contains(out.String(), want) {
				t.Errorf("styled output missing agent_end:\n%s", out.String())
			}
		})
	}
}

func TestSprint6Demos(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run(context.Background(), []string{"-scenario", "long-session"}, &out, &errOut); err != nil {
		t.Fatalf("long-session: %v\n%s", err, errOut.String())
	}
	for _, want := range []string{"compaction_start      threshold", "system prompt sections: base, tools, agents:AGENTS.md, env", "in the session file: 18 messages"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("long-session output lacks %q", want)
		}
	}
	out.Reset()
	if err := run(context.Background(), []string{"-scenario", "extensions"}, &out, &errOut); err != nil {
		t.Fatalf("extensions: %v", err)
	}
	for _, want := range []string{"Blocked by bashguard", "cache breakpoints the provider received: system:base, tool:ls"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("extensions output lacks %q", want)
		}
	}
}

func TestJSONOutputIsAValidEventStream(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run(context.Background(), []string{"-json"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	events, err := larptest.DecodeEventLines(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if events[len(events)-1].Type() != "agent_end" {
		t.Error("last event is not agent_end")
	}
}

func TestBadFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run(context.Background(), []string{"-scenario", "nope"}, &out, &errOut); err == nil || !strings.Contains(err.Error(), "unknown scenario") {
		t.Errorf("err = %v", err)
	}
	if err := run(context.Background(), []string{"-bogus"}, &out, &errOut); err == nil {
		t.Error("unknown flag accepted")
	}
}
