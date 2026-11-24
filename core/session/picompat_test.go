//go:build picompat

package session

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
)

// TestPiOpensLarpSessions writes sessions with larp, opens them with pi's own SessionManager
// (scripts/pi-compat/check.mjs) and compares pi's reading with larp's. It runs only with
// `-tags picompat` and a pi checkout in LARP_PI_DIR; CI runs it against the pinned commit.
func TestPiOpensLarpSessions(t *testing.T) {
	piDir := os.Getenv("LARP_PI_DIR")
	if piDir == "" {
		t.Fatal("set LARP_PI_DIR to a pi checkout (see scripts/pi-compat/README.md)")
	}
	node := os.Getenv("LARP_NODE")
	if node == "" {
		node = "node"
	}
	scripts, err := filepath.Abs(filepath.Join("..", "..", "scripts", "pi-compat"))
	if err != nil {
		t.Fatal(err)
	}

	// pi reads a file and returns what it makes of it.
	type piView struct {
		Version       int             `json:"version"`
		EntryCount    int             `json:"entryCount"`
		Name          *string         `json:"name"`
		ThinkingLevel string          `json:"thinkingLevel"`
		Model         *map[string]any `json:"model"`
		Messages      []string        `json:"messages"`
	}
	pi := func(t *testing.T, file string) piView {
		t.Helper()
		cmd := exec.Command(node, "--import", filepath.Join(scripts, "register.mjs"), filepath.Join(scripts, "check.mjs"), file)
		cmd.Env = append(os.Environ(), "PI_DIR="+piDir)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("pi could not read %s: %v\n%s", file, err, errOut.String())
		}
		var v piView
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatalf("pi's answer is not JSON: %v\n%s", err, out.String())
		}
		return v
	}

	compare := func(t *testing.T, s contract.Session, branch bool) {
		t.Helper()
		file := Path(s)
		got := pi(t, file)
		c, err := s.Context()
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 3 {
			t.Errorf("pi sees version %d", got.Version)
		}
		if got.EntryCount != len(s.Entries()) {
			t.Errorf("pi counts %d entries, larp wrote %d", got.EntryCount, len(s.Entries()))
		}
		want := describeAll(c.Messages)
		if strings.Join(got.Messages, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("pi's context differs from larp's\n  pi: %q\nlarp: %q", got.Messages, want)
		}
		if got.ThinkingLevel != c.ThinkingLevel {
			t.Errorf("thinking level: pi %q, larp %q", got.ThinkingLevel, c.ThinkingLevel)
		}
		if c.Model != nil {
			if got.Model == nil || (*got.Model)["provider"] != c.Model.Provider || (*got.Model)["modelId"] != c.Model.Model {
				t.Errorf("model: pi %v, larp %+v", got.Model, c.Model)
			}
		}
		_ = branch
	}

	st := NewJSONL(t.TempDir(), Options{})
	create := func() contract.Session {
		s, err := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	hint := &contract.CacheHint{Breakpoint: true, TTL: "1h"}

	t.Run("a session with every kind of entry and larp's extras", func(t *testing.T) {
		s := create()
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.SystemMessage{
			Timestamp: 1, Sections: []contract.Section{{Name: "base", Text: "Be brief.", Cache: hint}, {Name: "env", Text: "cwd: /r"}},
			ToolsAdded: []contract.ToolSpec{{Name: "read", Description: "Read", InputSchema: json.RawMessage(`{"type":"object"}`), Cache: hint}},
		}})
		mustAppend(t, s, &contract.ModelChangeEntry{Provider: "anthropic", Model: "claude-x"})
		mustAppend(t, s, &contract.ThinkingLevelChangeEntry{ThinkingLevel: "high"})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{
			ID: "u1", Timestamp: 2, Origin: contract.OriginPrompt, Cache: hint,
			Content: contract.Blocks{&contract.TextBlock{Text: "fix it", Cache: hint}},
		}})
		a1 := &contract.AssistantMessage{
			ID: "a1", Timestamp: 3, API: "anthropic-messages", Provider: "anthropic", Model: "claude-x", StopReason: contract.StopToolUse,
			Usage: &contract.Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15, Cost: &contract.Cost{Total: 0.01}},
			Content: contract.Blocks{
				&contract.ThinkingBlock{Thinking: "hm", Signature: "sig"},
				&contract.ToolCallBlock{ID: "c1", Name: "read", Args: json.RawMessage(`{"path":"a.go"}`), Cache: hint},
			},
		}
		mustAppend(t, s, &contract.MessageEntry{Message: a1})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.ToolResultMessage{
			ID: "r1", Timestamp: 4, ToolCallID: "c1", ToolName: "read", Content: contract.Blocks{&contract.TextBlock{Text: "package a"}},
			Details: json.RawMessage(`{"path":"a.go"}`),
		}})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.AssistantMessage{
			ID: "a2", Timestamp: 5, API: "anthropic-messages", Provider: "anthropic", Model: "claude-x", StopReason: contract.StopEndTurn,
			Content: contract.Blocks{&contract.TextBlock{Text: "done"}},
		}})
		mustAppend(t, s, &contract.CustomMessageEntry{CustomType: "note", Content: contract.Blocks{&contract.TextBlock{Text: "tabs"}}, Display: true})
		mustAppend(t, s, &contract.CustomEntry{CustomType: "state", Data: json.RawMessage(`{"n":1}`)})
		mustAppend(t, s, &contract.UsageEntry{Kind: "compaction", Provider: "anthropic", Model: "claude-x", Usage: contract.Usage{InputTokens: 1, TotalTokens: 1}})
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "demo"})
		mustAppend(t, s, &contract.LabelEntry{TargetID: s.Entries()[3].Base().ID, Label: "start"})
		mustAppend(t, s, &contract.BranchSummaryEntry{FromID: "x", Summary: "a branch"})
		compare(t, s, false)
		if got := pi(t, Path(s)); got.Name == nil || *got.Name != "demo" {
			t.Errorf("pi reads the name as %v", got.Name)
		}
	})

	t.Run("compaction and a context edit", func(t *testing.T) {
		s := create()
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.SystemMessage{Timestamp: 1, Sections: []contract.Section{{Name: "base", Text: "B"}}}})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u1", Timestamp: 2, Content: contract.Blocks{&contract.TextBlock{Text: "old"}}}})
		kept := mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u2", Timestamp: 3, Content: contract.Blocks{&contract.TextBlock{Text: "kept"}}}})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: kept.Base().ID, Replacement: &contract.ContextEditReplacement{Content: contract.Blocks{&contract.TextBlock{Text: "kept (edited)"}}}})
		mustAppend(t, s, &contract.CompactionEntry{
			Summary: "sum", FirstKeptEntryID: kept.Base().ID, TokensBefore: 100, TokensAfter: 30, Compactor: "digest", // larp's extras
			SystemMessage: &contract.SystemMessage{Timestamp: 1, Sections: []contract.Section{{Name: "base", Text: "B"}}},
		})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u3", Timestamp: 4, Content: contract.Blocks{&contract.TextBlock{Text: "after"}}}})
		compare(t, s, false)
	})

	t.Run("decision records (larp.decision custom entries)", func(t *testing.T) {
		s := create()
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u1", Timestamp: 1, Content: contract.Blocks{&contract.TextBlock{Text: "clean the build"}}}})
		log := decisionlog.New(s)
		id, err := log.Record(bg, &decisionlog.Record{
			Hook: "permission", Acted: false, Action: "ask", Reason: "destructive; p=0.93", LatencyMs: 80,
			Subject: decisionlog.Subject{Turn: 1, ToolCallID: "c1"},
			Classification: &contract.ClassifyResult{
				API: "typesafe-system-one", Provider: "typesafe", Model: "jev-latest", StopReason: contract.ClassifierStop,
				Answers: contract.Answers{"tier": &contract.ChoiceAnswer{Choice: "destructive", Probabilities: map[string]float64{"destructive": 0.93, "exec": 0.07}, Confidence: 0.93}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := log.Outcome(bg, decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeUserDenied}); err != nil {
			t.Fatal(err)
		}
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.AssistantMessage{ID: "a1", Timestamp: 2, Provider: "p", Model: "m", StopReason: contract.StopEndTurn, Content: contract.Blocks{&contract.TextBlock{Text: "skipped"}}}})
		// pi counts the decision entries as entries and leaves the conversation alone.
		compare(t, s, false)
	})

	t.Run("a branch (larp's own entry type)", func(t *testing.T) {
		s := create()
		u1 := mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u1", Timestamp: 1, Content: contract.Blocks{&contract.TextBlock{Text: "one"}}}})
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.AssistantMessage{ID: "a1", Timestamp: 2, Provider: "p", Model: "m", StopReason: contract.StopEndTurn, Content: contract.Blocks{&contract.TextBlock{Text: "two"}}}})
		if err := s.BranchFrom(bg, u1.Base().ID); err != nil {
			t.Fatal(err)
		}
		mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{ID: "u2", Timestamp: 3, Content: contract.Blocks{&contract.TextBlock{Text: "other"}}}})
		compare(t, s, true)
	})
}
