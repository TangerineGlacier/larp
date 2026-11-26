package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
)

// TestCompactCommand (TUI-029): /compact compacts now and says by how much; it is refused while
// the agent runs and before anything was said; with everything recent it says there is nothing to do.
func TestCompactCommand(t *testing.T) {
	defer verifyNoLeaks(t)
	long := strings.Repeat("words to fill the context ", 200)
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first: "+long).Build(),
		larptest.Turn().Text("second: "+long).Build(),
		larptest.Turn().Text("third: "+long).Build(),
	)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"compaction":{"keepRecentTokens":200}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true, PermissionMode: string(permission.ModeOff),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	submit(m, "/compact")
	if m.status != "nothing to compact yet" || m.running {
		t.Fatalf("before anything was said: %q", m.status)
	}

	for _, q := range []string{"one", "two", "three"} {
		submit(m, q)
		if q == "one" {
			submit(m, "/compact") // while running: refused (the editor queues text, not commands)
			if !strings.Contains(m.status, "once the agent is idle") {
				t.Errorf("during a run: %q", m.status)
			}
		}
		drainRun(t, m)
	}
	before, blocks := m.agent.ContextUsage().Tokens, len(m.blocks)
	if cmd := submit(m, "/compact keep the numbers"); cmd == nil || !m.running {
		t.Fatal("/compact did not start")
	}
	drainRun(t, m)
	view := plain(m.View().Content)
	if !strings.Contains(view, "Compacted the context:") || len(m.blocks) <= blocks {
		t.Fatalf("after /compact (%d blocks, were %d):\n%s", len(m.blocks), blocks, view)
	}
	if !strings.HasPrefix(m.status, "compacted to ") {
		t.Errorf("status %q", m.status)
	}
	if after := m.agent.ContextUsage().Tokens; after >= before {
		t.Errorf("context %d → %d tokens", before, after)
	}

	// Again at once: what is left is recent. One explanation is shown (the engine's, else larp's),
	// as a notice, not an error.
	submit(m, "/compact")
	drainRun(t, m)
	view = plain(m.View().Content)
	skipped, nothing := strings.Contains(view, "Compaction skipped"), strings.Contains(view, "Nothing to compact yet")
	if skipped == nothing || strings.Contains(view, "✗") { // one explanation, and not as an error
		t.Errorf("second /compact:\n%s", view)
	}
}

// TestCompactCommandAbort: esc while /compact runs stops it, and the context is as it was. The
// summary compactor asks the model, which is slow here, so there is time to press esc.
func TestCompactCommandAbort(t *testing.T) {
	defer verifyNoLeaks(t)
	// Long replies: the summary compactor sends them to the model, which is slow here.
	long := strings.Repeat("words to fill the context ", 1200)
	var turns []larptest.TurnScript
	for range 5 {
		turns = append(turns, larptest.Turn().Text(long).Build())
	}
	p := larptest.NewMockProvider(append(turns, larptest.Turn().Delay(2*time.Second).Text("a summary").Build())...)
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"compaction":{"keepRecentTokens":200}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true, Compactor: "summary",
		PermissionMode: string(permission.ModeOff),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, q := range []string{"one", "two", "three", "four", "five"} {
		submit(m, q)
		drainRun(t, m)
	}
	before := m.agent.ContextUsage().Tokens
	submit(m, "/compact keep the numbers")
	for deadline := time.Now().Add(5 * time.Second); p.Calls() < 6 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	m.Update(press("esc"))
	drainRun(t, m)
	// The focus text reached the summary compactor's request to the model.
	reqs := p.Requests()
	var sent []byte
	if len(reqs) >= 6 {
		sent, _ = json.Marshal(reqs[5])
	}
	if !strings.Contains(string(sent), "keep the numbers") {
		t.Error("the /compact text did not reach the compactor")
	}
	if view := plain(m.View().Content); !strings.Contains(view, "Compaction aborted") || strings.Contains(view, "Compacted the context") {
		t.Errorf("after esc:\n%s", view)
	}
	if after := m.agent.ContextUsage().Tokens; after != before {
		t.Errorf("an aborted compaction changed the context: %d → %d", before, after)
	}
}

// TestCompactSkipIsANotice: the engine's "compaction skipped" answers a /compact as a notice, once;
// during a run's own compaction it is a note too (nothing was lost), once a session.
func TestCompactSkipIsANotice(t *testing.T) {
	defer verifyNoLeaks(t)
	m := newTUIModel(context.Background(), newRuntime(t, larptest.NewMockProvider(), ""), nil)
	defer m.close()
	m.manualCompact = true
	m.apply(&contract.CompactionStart{Reason: "manual", TokensBefore: 100})
	m.apply(&contract.ErrorEvent{Message: "Compaction skipped: digest found nothing old enough to summarize; the context is unchanged.", Code: "compaction_skipped"})
	m.apply(&contract.CompactionEnd{TokensAfter: 100})
	var b strings.Builder
	for _, bl := range m.blocks {
		b.WriteString(plain(bl.render(80)))
	}
	if got := b.String(); strings.Contains(got, "✗") || strings.Count(got, "Compaction skipped") != 1 || strings.Contains(got, "Nothing to compact") {
		t.Errorf("manual skip:\n%s", got)
	}

	m.blocks, m.manualCompact = nil, false // a run's own compaction: a note, once
	m.apply(&contract.ErrorEvent{Message: "Compaction skipped: x", Code: "compaction_skipped"})
	m.apply(&contract.ErrorEvent{Message: "Compaction skipped: x", Code: "compaction_skipped"})
	if len(m.blocks) == 0 || strings.Contains(plain(m.blocks[len(m.blocks)-1].render(80)), "✗") {
		t.Error("a skip outside /compact shows as an error")
	}
	var notes int
	for _, bl := range m.blocks {
		notes += strings.Count(plain(bl.render(80)), "Compaction skipped")
	}
	if notes != 1 {
		t.Errorf("%d notes, want 1", notes)
	}
}
