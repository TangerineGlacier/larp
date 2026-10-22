package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/larptest"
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
