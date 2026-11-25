package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// pickerWith opens /model with an Anthropic key in the environment and no other keys.
func pickerWith(t *testing.T, filter string) *tuiModel {
	t.Helper()
	noKeys(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	rt := newRuntime(t, larptest.NewMockProvider(), "")
	m := newTUIModel(context.Background(), rt, nil)
	t.Cleanup(m.close)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.openModelPicker(filter)
	return m
}

func selectedRef(m *tuiModel) string {
	it, _ := m.picker.selected()
	return it.value
}

func TestModelPickerGroupsByKey(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) }) // last: after the picker's model and runtime close
	m := pickerWith(t, "")
	p := m.picker
	// The provider with a key comes first, under a heading saying where its key is from.
	var heads []pickItem
	for _, it := range p.shown {
		if it.header {
			heads = append(heads, it)
		}
	}
	if len(heads) < 2 || heads[0].label != "anthropic" || !strings.Contains(heads[0].detail, "key from $ANTHROPIC_API_KEY") {
		t.Fatalf("first heading %+v", heads[0])
	}
	if !strings.HasPrefix(heads[1].detail, "needs key") {
		t.Errorf("a provider without a key: %+v", heads[1])
	}
	// Rows say "needs key" once, in the heading, not on each model.
	view := plain(p.view())
	if strings.Count(view, "needs key") > len(heads) {
		t.Errorf("needs key repeated per row:\n%s", view)
	}
	// Columns line up: every row of a group has its price column end in the same place.
	ends := map[int]bool{}
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, "claude-sonnet-") || strings.Contains(l, "claude-opus-") {
			ends[strings.Index(l, " / ")] = true
		}
	}
	if len(ends) > 2 { // "$5 / $25" and "$10 / $50" differ in where " / " sits, but are right-aligned as a whole
		t.Errorf("prices not aligned: %v\n%s", ends, view)
	}
	// The input is not drawn under the picker.
	if strings.Contains(plain(m.View().Content), "Ask anything") {
		t.Error("the editor shows under the picker")
	}
}

func TestModelPickerHidesSnapshots(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) }) // last: after the picker's model and runtime close
	m := pickerWith(t, "haiku-4-5")
	p := m.picker
	for _, it := range p.shown {
		if strings.HasSuffix(it.value, "-20251001") {
			t.Fatalf("dated snapshot shown by default: %s", it.value)
		}
	}
	m.openModelPicker("")
	p = m.picker
	deprecated := 0
	for _, o := range m.rt.Models() {
		if o.Status == "deprecated" {
			deprecated++
		}
	}
	for _, it := range p.shown {
		if !it.header && !it.current && strings.Contains(it.note, "deprecated") {
			t.Errorf("deprecated model shown: %s", it.value)
		}
	}
	if deprecated == 0 {
		t.Error("the catalog marks no model deprecated; the check above proves nothing")
	}
	m.openModelPicker("haiku-4-5")
	p = m.picker
	if p.hiddenN == 0 || !strings.Contains(plain(p.view()), "tab shows") {
		t.Errorf("no hint about hidden models (%d):\n%s", p.hiddenN, plain(p.view()))
	}
	m.Update(press("tab"))
	found := false
	for _, it := range p.shown {
		found = found || strings.HasSuffix(it.value, "-20251001")
	}
	if !found {
		t.Error("tab did not show the snapshot")
	}
	m.Update(press("tab"))

	// A filter that only a hidden model matches shows it anyway, and says so.
	m.picker.filter.SetValue("20251001")
	m.picker.apply()
	if !p.fellBack || len(p.shown) == 0 || !strings.Contains(plain(p.view()), "nothing else matched") {
		t.Errorf("fallback to hidden models: fellBack %v, %d rows", p.fellBack, len(p.shown))
	}
}

func TestModelPickerFilters(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) }) // last: after the picker's model and runtime close
	m := pickerWith(t, "son55")
	if got := selectedRef(m); got != "anthropic/claude-sonnet-5-5" {
		t.Errorf("fuzzy son55 selects %q", got)
	}
	m.picker.filter.SetValue("@goog flash")
	m.picker.apply()
	m.picker.first()
	for _, it := range m.picker.shown {
		if !it.header && (it.model.Provider != "google" || !strings.Contains(it.search, "flash")) {
			t.Errorf("@goog flash shows %s", it.value)
		}
	}
	if len(m.picker.shown) == 0 {
		t.Error("@goog flash shows nothing")
	}
	// A typed reference that matches nothing is still offered as is.
	m.picker.filter.SetValue("ollama/qwen3.5")
	m.picker.apply()
	if len(m.picker.shown) != 0 || !strings.Contains(plain(m.picker.view()), "enter uses") {
		t.Errorf("typed reference: %d rows", len(m.picker.shown))
	}
}

func TestModelPickerMovesOverHeadings(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) }) // last: after the picker's model and runtime close
	m := pickerWith(t, "")
	p := m.picker
	for range 60 {
		m.Update(press("down"))
		if p.shown[p.cursor].header {
			t.Fatalf("cursor on a heading at %d", p.cursor)
		}
	}
	m.Update(press("end"))
	last := p.cursor
	m.Update(press("down")) // wraps to the first model, past the first heading
	if p.cursor == last || p.shown[p.cursor].header || p.cursor != 1 {
		t.Errorf("wrap: cursor %d", p.cursor)
	}
	m.Update(press("up"))
	if p.cursor != last {
		t.Errorf("up from the first row: %d, want %d", p.cursor, last)
	}
	m.Update(press("home"))
	m.Update(press("pgdown"))
	if p.shown[p.cursor].header || p.cursor <= 1 {
		t.Errorf("pgdown: cursor %d", p.cursor)
	}
}

func TestModelPickerThinkingAndRecent(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) }) // last: after the picker's model and runtime close
	m := pickerWith(t, "claude-opus-5-5")
	rt := m.rt
	if !strings.Contains(plain(m.picker.view()), "[off]") {
		t.Fatalf("thinking row:\n%s", plain(m.picker.view()))
	}
	m.Update(press("right"))
	m.Update(press("right"))
	if !strings.Contains(plain(m.picker.view()), "[low]") {
		t.Errorf("→→ from off:\n%s", plain(m.picker.view()))
	}
	m.Update(press("enter"))
	if info := rt.Agent().Provider().Info(); info.ID != "claude-opus-5-5" || rt.Agent().Thinking() != contract.ThinkingLow {
		t.Fatalf("switched to %s at %q", info.ID, rt.Agent().Thinking())
	}
	if got := rt.RecentModels(); len(got) == 0 || got[0] != "anthropic/claude-opus-5-5" {
		t.Errorf("recent %v", got)
	}

	// Reopened: Recent first, holding the current model, selected.
	m.openModelPicker("")
	p := m.picker
	if !p.shown[0].header || p.shown[0].label != recentGroup || p.shown[1].value != "anthropic/claude-opus-5-5" || !p.shown[1].current {
		t.Fatalf("recent section: %+v %+v", p.shown[0], p.shown[1])
	}
	if p.cursor != 1 {
		t.Errorf("cursor %d, want the current model", p.cursor)
	}
	// Recent is left out while filtering, so a model does not show twice.
	p.filter.SetValue("opus-5-5")
	p.apply()
	n := 0
	for _, it := range p.shown {
		if it.value == "anthropic/claude-opus-5-5" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("filtered: the model shows %d times", n)
	}
}

func TestHeaderWithoutAModel(t *testing.T) {
	defer verifyNoLeaks(t)
	noKeys(t)
	rt, err := app.Open(context.Background(), app.Config{Home: t.TempDir(), CWD: t.TempDir(), NoSession: true, Interactive: true, PermissionMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if h := plain(m.header()); !strings.Contains(h, "no model · /model to pick one") || strings.Contains(h, "none/no-model") {
		t.Errorf("header %q", h)
	}
}

func TestModelPickerFormatting(t *testing.T) {
	for in, want := range map[int]string{0: "—", 131_072: "131k", 200_000: "200k", 1_000_000: "1M", 1_048_576: "1M", 2_500_000: "2.5M"} {
		if got := ctxShort(in); got != want {
			t.Errorf("ctxShort(%d) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		in, out float64
		want    string
	}{{3, 15, "$3 / $15"}, {0.1, 0.4, "$0.10 / $0.40"}, {1.25, 10, "$1.25 / $10"}, {0, 0, "free"}} {
		if got := priceShort(&contract.ModelPricing{InputPerMTok: c.in, OutputPerMTok: c.out}); got != c.want {
			t.Errorf("priceShort(%v, %v) = %q, want %q", c.in, c.out, got, c.want)
		}
	}
	if priceShort(nil) != "—" || thousands(1000000) != "1,000,000" || thousands(999) != "999" {
		t.Error("priceShort(nil) or thousands")
	}
	for id, hidden := range map[string]bool{
		"claude-haiku-4-5-20251001": true, "gemini-3.1-pro-preview": true, "gemini-2.5-computer-use-preview-10-2025": true,
		"claude-haiku-4-5": false, "gemini-flash-latest": false, "gpt-oss-120b": false,
	} {
		if hiddenModelID.MatchString(id) != hidden {
			t.Errorf("hidden(%s) = %v", id, !hidden)
		}
	}
	if !subsequence("son55", "claudesonnet55") || subsequence("o", "opus") || subsequence("xyz", "claudesonnet55") {
		t.Error("subsequence")
	}
}

func TestModelPickerFitsNarrowWindows(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	m := pickerWith(t, "son")
	for _, width := range []int{60, 80, 100} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		for _, l := range strings.Split(plain(m.picker.view()), "\n") {
			if strings.Contains(l, "Sonnet") && !strings.Contains(l, "──") && !strings.Contains(l, "context") &&
				(!strings.Contains(l, " / $") || !strings.HasSuffix(strings.TrimRight(l, " "), "▣")) {
				t.Errorf("width %d: price or capabilities cut off: %q", width, l)
			}
			if w := len([]rune(l)); w > width {
				t.Errorf("width %d: line of %d: %q", width, w, l)
			}
		}
	}
	if got := fitColumns([]int{30, 34, 5, 15, 3}, 200); got[0] != 30 || got[1] != 34 {
		t.Errorf("wide window shrank columns: %v", got)
	}
	if got := fitColumns([]int{30, 34, 5, 15, 3}, 60); got[1] != 0 || got[0] < 14 {
		t.Errorf("narrow window: %v", got)
	}
}
