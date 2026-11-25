package decide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	sysprompt "github.com/TangerineGlacier/larp/core/prompt"
)

// skillsSection is the "skills" section as prompt.Build writes it (pi's format).
func skillsSection(names ...string) string {
	var b strings.Builder
	b.WriteString("The following skills provide specialized instructions for specific tasks.\nUse the read tool to load a skill's file when the task matches its description.\n")
	b.WriteString("Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls.\n\n<available_skills>\n")
	for _, n := range names {
		fmt.Fprintf(&b, "  <skill>\n    <name>%s</name>\n    <description>How to do %s things.</description>\n    <location>/skills/%s/SKILL.md</location>\n  </skill>\n", n, n, n)
	}
	b.WriteString("</available_skills>")
	return b.String()
}

func skillNames(n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("skill-%02d", i))
	}
	return out
}

// memEntries stands in for the session's custom entries.
type memEntries struct{ data map[string][]json.RawMessage }

func (m *memEntries) append(_ context.Context, typ string, data json.RawMessage) error {
	if m.data == nil {
		m.data = map[string][]json.RawMessage{}
	}
	m.data[typ] = append(m.data[typ], data)
	return nil
}

func (m *memEntries) list(typ string) []json.RawMessage { return m.data[typ] }

func testSkills(t *testing.T, mode policy.Mode, cls contract.Classifier, store *memEntries, thresholds map[string]float64) (*skillPicker, contract.Session) {
	t.Helper()
	sess := newMemorySession(t)
	return &skillPicker{appendEntry: store.append, entries: store.list, d: Deps{
		Hook: policy.HookSkills, Policy: policy.HookPolicy{Mode: mode, Tiers: []string{"mock"}, Thresholds: thresholds},
		Classifier: cls, Log: decisionlog.New(sess), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}, sess
}

// skillRequest is a request whose system message lists names, ending in the user's message.
func skillRequest(names []string, user string, more ...contract.Message) *contract.RequestState {
	msgs := contract.Messages{
		&contract.SystemMessage{Sections: []contract.Section{{Name: "base", Text: "You are larp."}, {Name: "skills", Text: skillsSection(names...)}}},
		userMsg(user, contract.OriginPrompt),
	}
	return &contract.RequestState{Turn: 1, RunID: "r1", Messages: append(msgs, more...)}
}

// listed returns the skills the request's skills section lists.
func listed(st *contract.RequestState) []string {
	for _, m := range st.Messages {
		if sm, ok := m.(*contract.SystemMessage); ok {
			for _, s := range sm.Sections {
				if s.Name == "skills" {
					return skillsInSection(s.Text)
				}
			}
		}
	}
	return nil
}

// keep5 says yes to skill-00 … skill-04 and no to the rest.
func keep5(n int) *larptest.MockClassifier {
	cls := larptest.NewMockClassifier()
	for i, name := range skillNames(n) {
		p := 0.1
		if i < 5 {
			p = 0.9
		}
		cls.Bool(QuestionSkillPrefix+name, p)
	}
	return cls
}

// With 50 skills, a Bool per skill decides which the first request lists; the choice is saved
// and later requests list the same without asking.
func TestSkillSelectionWithFiftySkills(t *testing.T) {
	names := skillNames(50)
	cls := keep5(50)
	store := &memEntries{}
	p, sess := testSkills(t, policy.ModeOn, cls, store, nil)
	st := skillRequest(names, "fix the login form")
	if err := p.prepare(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	if got := listed(st); !slices.Equal(got, names[:5]) {
		t.Fatalf("listed %q", got)
	}
	if n := len(cls.Requests()[0].Questions); n != 50 {
		t.Errorf("%d questions", n)
	}
	q, _ := cls.Requests()[0].Questions[QuestionSkillPrefix+"skill-07"].(*contract.BoolQuestion)
	if q == nil || !strings.Contains(q.Instructions, "How to do skill-07 things.") {
		t.Errorf("question %+v", q)
	}
	// Other sections are untouched.
	if base := st.Messages[0].(*contract.SystemMessage).Sections[0]; base.Text != "You are larp." {
		t.Errorf("base %q", base.Text)
	}
	if len(store.list(SkillSelectionEntry)) != 1 {
		t.Errorf("entries %d", len(store.list(SkillSelectionEntry)))
	}
	d := lastDecision(t, sess)
	if d.Hook != "skills" || !d.Acted || d.Action != "select" || !strings.Contains(d.Reason, "kept 5 of 50") {
		t.Errorf("decision %+v", d.Record)
	}

	// The next request, and a continuation, list the same skills without asking.
	st2 := skillRequest(names, "fix the login form", toolResult())
	_ = p.prepare(context.Background(), st2)
	st3 := skillRequest(names, "and the signup form too")
	_ = p.prepare(context.Background(), st3)
	if !slices.Equal(listed(st2), names[:5]) || !slices.Equal(listed(st3), names[:5]) || cls.Calls() != 1 {
		t.Errorf("later: %q %q, %d calls", listed(st2), listed(st3), cls.Calls())
	}
}

// At or below the count nothing is asked; the count is a threshold.
func TestSkillSelectionOnlyAboveTheCount(t *testing.T) {
	cls := keep5(50)
	p, sess := testSkills(t, policy.ModeOn, cls, &memEntries{}, nil)
	st := skillRequest(skillNames(DefaultSkillCount), "go")
	_ = p.prepare(context.Background(), st)
	p2, _ := testSkills(t, policy.ModeOn, cls, &memEntries{}, map[string]float64{ThresholdSkillCount: 60})
	st2 := skillRequest(skillNames(50), "go")
	_ = p2.prepare(context.Background(), st2)
	if cls.Calls() != 0 || len(listed(st)) != DefaultSkillCount || len(listed(st2)) != 50 || len(decisions(t, sess)) != 0 {
		t.Errorf("%d calls, listed %d and %d", cls.Calls(), len(listed(st)), len(listed(st2)))
	}
}

// Invoking a skill that was left out adds it from then on: later changes only add.
func TestInvokedSkillIsAdded(t *testing.T) {
	names := skillNames(50)
	store := &memEntries{}
	p, _ := testSkills(t, policy.ModeOn, keep5(50), store, nil)
	_ = p.prepare(context.Background(), skillRequest(names, "go"))
	expanded := "<skill name=\"skill-30\" location=\"/skills/skill-30/SKILL.md\">\nReferences are relative to /skills/skill-30.\n\nDo it.\n</skill>"
	st := skillRequest(names, expanded)
	_ = p.prepare(context.Background(), st)
	want := append(slices.Clone(names[:5]), "skill-30")
	if got := listed(st); !slices.Equal(got, want) {
		t.Errorf("listed %q", got)
	}
	if len(store.list(SkillSelectionEntry)) != 2 {
		t.Errorf("entries %d", len(store.list(SkillSelectionEntry)))
	}
}

// A resumed session lists what was chosen before, without asking.
func TestSkillSelectionSurvivesResume(t *testing.T) {
	names := skillNames(50)
	store := &memEntries{}
	p, _ := testSkills(t, policy.ModeOn, keep5(50), store, nil)
	_ = p.prepare(context.Background(), skillRequest(names, "go"))

	cls := larptest.NewMockClassifier()
	resumed, _ := testSkills(t, policy.ModeOn, cls, store, nil)
	st := skillRequest(names, "more")
	_ = resumed.prepare(context.Background(), st)
	if got := listed(st); !slices.Equal(got, names[:5]) || cls.Calls() != 0 {
		t.Errorf("listed %q, %d calls", got, cls.Calls())
	}
}

// In shadow mode the choice is recorded, and the prompt and session are left alone.
func TestSkillSelectionShadow(t *testing.T) {
	names := skillNames(50)
	store := &memEntries{}
	p, sess := testSkills(t, policy.ModeShadow, keep5(50), store, nil)
	st := skillRequest(names, "go")
	_ = p.prepare(context.Background(), st)
	if len(listed(st)) != 50 || len(store.list(SkillSelectionEntry)) != 0 {
		t.Errorf("listed %d, entries %d", len(listed(st)), len(store.list(SkillSelectionEntry)))
	}
	if d := lastDecision(t, sess); d.Acted || !strings.Contains(d.Reason, "kept 5 of 50") {
		t.Errorf("decision %+v", d.Record)
	}
}

// A backend that is down keeps every skill, and the next user request asks again.
func TestSkillSelectionDownBackend(t *testing.T) {
	names := skillNames(50)
	cls := larptest.NewMockClassifier().FailFirst(1, errors.New("backend down"))
	for _, n := range names {
		cls.Bool(QuestionSkillPrefix+n, 0.9)
	}
	p, sess := testSkills(t, policy.ModeOn, cls, &memEntries{}, nil)
	st := skillRequest(names, "go")
	_ = p.prepare(context.Background(), st)
	if len(listed(st)) != 50 || !strings.Contains(lastDecision(t, sess).Error, "backend down") {
		t.Errorf("listed %d", len(listed(st)))
	}
	_ = p.prepare(context.Background(), skillRequest(names, "again"))
	if cls.Calls() != 2 {
		t.Errorf("%d calls", cls.Calls())
	}
}

func TestSkillsInSection(t *testing.T) {
	text := skillsSection("a&b", "plain")
	text = strings.Replace(text, "<name>a&b</name>", "<name>a&amp;b</name>", 1)
	if got := skillsInSection(text); !slices.Equal(got, []string{"a&b", "plain"}) {
		t.Errorf("%q", got)
	}
	kept := keepSkills(text, map[string]bool{"a&b": true})
	if got := skillsInSection(kept); !slices.Equal(got, []string{"a&b"}) || !strings.HasSuffix(kept, "</available_skills>") {
		t.Errorf("kept %q", kept)
	}
}

// The hook reads the skills section sysprompt.Build really writes.
func TestSkillsSectionFromThePromptBuilder(t *testing.T) {
	home := t.TempDir()
	for _, n := range skillNames(25) {
		dir := filepath.Join(home, sysprompt.SkillsDir, n)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("---\nname: %s\ndescription: Steps for %s & friends.\n---\nDo the thing.\n", n, n)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sections, err := sysprompt.Build(context.Background(), contract.PromptContext{CWD: t.TempDir(), GlobalDir: home}, sysprompt.Options{})
	if err != nil {
		t.Fatal(err)
	}
	msgs := contract.Messages{&contract.SystemMessage{Sections: sections}}
	skills := listedSkills(msgs)
	if len(skills) != 25 || skills[3].name != "skill-03" || skills[3].description != "Steps for skill-03 & friends." {
		t.Fatalf("read %d skills: %+v", len(skills), skills[:min(3, len(skills))])
	}
	rewriteSkills(msgs, map[string]bool{"skill-03": true})
	if got := listedSkills(msgs); len(got) != 1 || got[0].name != "skill-03" {
		t.Errorf("after rewriting %+v", got)
	}
}
