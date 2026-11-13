package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

var bg = context.Background()

func user(text string) *contract.MessageEntry {
	return &contract.MessageEntry{Message: &contract.UserMessage{ID: "u-" + text, Timestamp: 1, Content: contract.Blocks{&contract.TextBlock{Text: text}}, Origin: contract.OriginPrompt}}
}

func assistant(text string, calls ...string) *contract.MessageEntry {
	m := &contract.AssistantMessage{
		ID: "a-" + text, Timestamp: 2, Provider: "p", Model: "m", StopReason: contract.StopEndTurn,
		Content: contract.Blocks{&contract.TextBlock{Text: text}},
	}
	for _, c := range calls {
		m.Content = append(m.Content, &contract.ToolCallBlock{ID: c, Name: "ls", Args: json.RawMessage(`{}`)})
		m.StopReason = contract.StopToolUse
	}
	return &contract.MessageEntry{Message: m}
}

func result(call string) *contract.MessageEntry {
	return &contract.MessageEntry{Message: &contract.ToolResultMessage{
		ID: "r-" + call, Timestamp: 3, ToolCallID: call, ToolName: "ls",
		Content: contract.Blocks{&contract.TextBlock{Text: "ok"}},
	}}
}

func counterOpts() Options {
	var mu sync.Mutex
	n := 0
	t := time.UnixMilli(1792000000000)
	return Options{
		NewID: func() string { mu.Lock(); defer mu.Unlock(); n++; return fmt.Sprintf("id%03d", n) },
		Clock: func() time.Time { mu.Lock(); defer mu.Unlock(); t = t.Add(time.Second); return t },
	}
}

// stores runs fn against every store implementation: they share one contract.
func stores(t *testing.T, fn func(t *testing.T, s contract.SessionStore)) {
	t.Run("memory", func(t *testing.T) { fn(t, NewMemory(counterOpts())) })
	t.Run("jsonl", func(t *testing.T) { fn(t, NewJSONL(t.TempDir(), counterOpts())) })
}

func texts(msgs contract.Messages) string {
	var out []string
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.UserMessage:
			out = append(out, "U:"+m.Content.Text())
		case *contract.AssistantMessage:
			out = append(out, "A:"+m.Content.Text())
		case *contract.ToolResultMessage:
			out = append(out, "R:"+m.ToolCallID)
		case *contract.CompactionSummaryMessage:
			out = append(out, "S:"+m.Summary)
		}
	}
	return strings.Join(out, " ")
}

func mustAppend(t *testing.T, s contract.Session, e contract.SessionEntry) contract.SessionEntry {
	t.Helper()
	out, err := s.Append(bg, e)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAppendAndBuildContext(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, err := st.Create(bg, contract.CreateOptions{CWD: "/repo"})
		if err != nil {
			t.Fatal(err)
		}
		h := s.Header()
		if h.Type != "session" || h.Version != 3 || h.CWD != "/repo" || h.ID == "" || s.LeafID() != "" {
			t.Errorf("header %+v leaf %q", h, s.LeafID())
		}
		e1 := mustAppend(t, s, user("hi"))
		if e1.Base().ParentID != nil || e1.Base().ID == "" || e1.Base().Timestamp == 0 {
			t.Errorf("first entry base %+v", e1.Base())
		}
		e2 := mustAppend(t, s, assistant("calling", "c1"))
		if *e2.Base().ParentID != e1.Base().ID || s.LeafID() != e2.Base().ID {
			t.Error("parent/leaf not linked")
		}
		mustAppend(t, s, result("c1"))
		mustAppend(t, s, &contract.ModelChangeEntry{Provider: "anthropic", Model: "big"})
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "demo"})
		mustAppend(t, s, &contract.CustomEntry{CustomType: "ext", Data: json.RawMessage(`{}`)})
		mustAppend(t, s, assistant("done"))
		msgs, model, err := s.BuildContext()
		if err != nil || texts(msgs) != "U:hi A:calling R:c1 A:done" {
			t.Errorf("context %q %v", texts(msgs), err)
		}
		// As in pi, the model in effect is the later of the last model_change and the last assistant
		// message; here the assistant message ("p"/"m") came after the change to "big".
		if model == nil || model.Provider != "p" || model.Model != "m" {
			t.Errorf("model %+v", model)
		}
		if len(s.Entries()) != 7 {
			t.Errorf("%d entries", len(s.Entries()))
		}
		if _, err := s.Append(bg, nil); err == nil {
			t.Error("nil entry accepted")
		}
		ctx, cancel := context.WithCancel(bg)
		cancel()
		if _, err := s.Append(ctx, user("x")); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled append: %v", err)
		}
	})
}

func TestBranchAndPath(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		u1 := mustAppend(t, s, user("one"))
		a1 := mustAppend(t, s, assistant("first answer"))
		mustAppend(t, s, user("two"))
		mustAppend(t, s, assistant("second answer"))

		// Rewind to after the first answer and take another direction.
		if err := s.BranchFrom(bg, a1.Base().ID); err != nil {
			t.Fatal(err)
		}
		mustAppend(t, s, user("alternative"))
		msgs, _, _ := s.BuildContext()
		if texts(msgs) != "U:one A:first answer U:alternative" {
			t.Errorf("branched context %q", texts(msgs))
		}
		path, err := s.PathTo("")
		if err != nil || len(path) != 4 || path[0].Base().ID != u1.Base().ID {
			t.Errorf("path %d %v", len(path), err)
		}
		if _, ok := path[2].(*contract.BranchEntry); !ok {
			t.Errorf("branch entry missing from path: %T", path[2])
		}
		if _, err := s.PathTo("nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown entry: %v", err)
		}
		if err := s.BranchFrom(bg, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("branch unknown: %v", err)
		}
	})
}

func TestBranchRejectsUnansweredToolCalls(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, user("go"))
		call := mustAppend(t, s, assistant("calling", "c1", "c2"))
		r1 := mustAppend(t, s, result("c1"))
		r2 := mustAppend(t, s, result("c2"))
		for _, id := range []string{call.Base().ID, r1.Base().ID} {
			if err := s.BranchFrom(bg, id); err == nil || !strings.Contains(err.Error(), "has no result") {
				t.Errorf("branch at %s: %v", id, err)
			}
		}
		if err := s.BranchFrom(bg, r2.Base().ID); err != nil {
			t.Errorf("branch after all results: %v", err)
		}
	})
}

func TestCompactionInContext(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, user("old one"))
		mustAppend(t, s, assistant("old answer"))
		kept := mustAppend(t, s, user("recent"))
		mustAppend(t, s, assistant("recent answer"))
		mustAppend(t, s, &contract.CompactionEntry{Summary: "summary", FirstKeptEntryID: kept.Base().ID, TokensBefore: 100, TokensAfter: 40, Compactor: "digest"})
		mustAppend(t, s, user("after"))
		msgs, _, _ := s.BuildContext()
		if texts(msgs) != "S:summary U:recent A:recent answer U:after" {
			t.Errorf("compacted context %q", texts(msgs))
		}
		if len(s.Entries()) != 6 {
			t.Error("compaction must keep the full history")
		}
		// A compaction whose kept entry is not on the path keeps only what follows it.
		s2, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s2, user("x"))
		mustAppend(t, s2, &contract.CompactionEntry{Summary: "summary", FirstKeptEntryID: "elsewhere"})
		mustAppend(t, s2, user("y"))
		if m, _, _ := s2.BuildContext(); texts(m) != "S:summary U:y" {
			t.Errorf("dangling kept id: %q", texts(m))
		}
	})
}

func TestForkAndList(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/repo/a"})
		u := mustAppend(t, s, user("first question\nsecond line"))
		a := mustAppend(t, s, assistant("answer"))
		mustAppend(t, s, user("follow-up"))
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "my session"})
		other, _ := st.Create(bg, contract.CreateOptions{CWD: "/repo/b"})
		mustAppend(t, other, user("elsewhere"))

		f, err := st.Fork(bg, s.Header().ID, a.Base().ID)
		if err != nil {
			t.Fatal(err)
		}
		fh := f.Header()
		if fh.ParentSession != parentRef(s) || fh.ForkedFromEntryID != a.Base().ID || fh.CWD != "/repo/a" || fh.ID == s.Header().ID {
			t.Errorf("fork header %+v", fh)
		}
		entries := f.Entries()
		if len(entries) != 2 || entries[0].Base().ID != u.Base().ID || entries[1].Base().ID != a.Base().ID || f.LeafID() != a.Base().ID {
			t.Errorf("fork entries %d", len(entries))
		}
		mustAppend(t, f, user("in the fork"))
		if m, _, _ := f.BuildContext(); texts(m) != "U:first question\nsecond line A:answer U:in the fork" {
			t.Errorf("fork context %q", texts(m))
		}
		if m, _, _ := s.BuildContext(); texts(m) != "U:first question\nsecond line A:answer U:follow-up" {
			t.Errorf("forking changed the source: %q", texts(m))
		}
		if _, err := st.Fork(bg, s.Header().ID, ""); err == nil {
			t.Error("fork without entry accepted")
		}
		if _, err := st.Fork(bg, "missing", "x"); !errors.Is(err, ErrNotFound) {
			t.Errorf("fork unknown session: %v", err)
		}

		all, err := st.List(bg, contract.ListFilter{})
		if err != nil || len(all) != 3 {
			t.Fatalf("list all: %d %v", len(all), err)
		}
		for i := 1; i < len(all); i++ {
			if all[i-1].UpdatedAt < all[i].UpdatedAt {
				t.Error("list not sorted by UpdatedAt desc")
			}
		}
		onlyA, _ := st.List(bg, contract.ListFilter{CWD: "/repo/a"})
		var orig contract.SessionSummary
		for _, sum := range onlyA {
			if sum.ID == s.Header().ID {
				orig = sum
			}
		}
		if len(onlyA) != 2 || orig.Name != "my session" || orig.FirstUserText != "first question" || orig.MessageCount != 3 {
			t.Errorf("filtered list %+v", onlyA)
		}
		if lim, _ := st.List(bg, contract.ListFilter{Limit: 1}); len(lim) != 1 {
			t.Errorf("limit: %d", len(lim))
		}
		if _, err := st.Open(bg, "missing"); !errors.Is(err, ErrNotFound) {
			t.Errorf("open unknown: %v", err)
		}
		re, err := st.Open(bg, s.Header().ID)
		if err != nil || re.LeafID() != s.LeafID() {
			t.Errorf("reopen: %v", err)
		}
	})
}

func TestConcurrentAppends(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.Append(bg, user(fmt.Sprint(i))); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		entries := s.Entries()
		if len(entries) != 50 {
			t.Fatalf("%d entries", len(entries))
		}
		for i := 1; i < len(entries); i++ { // appends are serialized into one chain
			if *entries[i].Base().ParentID != entries[i-1].Base().ID {
				t.Fatal("concurrent appends broke the chain")
			}
		}
	})
}

// --- JSONL specifics ---

func TestJSONLFileFormatAndReopen(t *testing.T) {
	home := t.TempDir()
	st := NewJSONL(home, counterOpts())
	s, _ := st.Create(bg, contract.CreateOptions{CWD: "/Users/me/my project"})
	mustAppend(t, s, user("hi"))
	mustAppend(t, s, assistant("hello"))
	path := Path(s)
	if !strings.HasPrefix(path, filepath.Join(home, "sessions", "-Users-me-my-project")) || !strings.HasSuffix(path, "_id001.jsonl") {
		t.Errorf("path %s", path)
	}
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], `{"type":"session","version":3,"id":"id001","timestamp":"`) || !strings.HasPrefix(lines[1], `{"type":"message","id":"id002","parentId":null,"timestamp":"`) {
		t.Errorf("file:\n%s", data)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("session file mode %v; sessions can hold secrets", fi.Mode().Perm())
	}
	re, err := NewJSONL(home, counterOpts()).Open(bg, "id001")
	if err != nil {
		t.Fatal(err)
	}
	if m, _, _ := re.BuildContext(); texts(m) != "U:hi A:hello" || Warnings(re) != nil {
		t.Errorf("reopened %q warnings %v", texts(m), Warnings(re))
	}
	// Appending to the reopened session continues the chain in the same file.
	mustAppend(t, re, user("again"))
	if data2, _ := os.ReadFile(path); strings.Count(string(data2), "\n") != 4 {
		t.Errorf("file after append:\n%s", data2)
	}
	mem, _ := NewMemory(Options{}).Create(bg, contract.CreateOptions{CWD: "/r"})
	if Path(mem) != "" || Warnings(mem) != nil {
		t.Error("helpers on non-JSONL sessions")
	}
	if st.Dir() != filepath.Join(home, "sessions") {
		t.Error("Dir")
	}
}

func TestJSONLTornLastLineAndBadLines(t *testing.T) {
	home := t.TempDir()
	st := NewJSONL(home, counterOpts())
	s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
	mustAppend(t, s, user("one"))
	mustAppend(t, s, assistant("two"))
	path := Path(s)
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	_, _ = f.WriteString(`{"type":"message","id":"zz","parentId":"id003","timestamp":5,"message":{"role":"us`) // crash mid-write
	_ = f.Close()
	re, err := st.OpenFile(bg, path)
	if err != nil {
		t.Fatal(err)
	}
	w := Warnings(re)
	if len(w) != 1 || !strings.Contains(w[0], "incomplete last line") {
		t.Errorf("warnings %v", w)
	}
	if m, _, _ := re.BuildContext(); texts(m) != "U:one A:two" {
		t.Errorf("context %q", texts(m))
	}
	// The next append starts on its own line, and the file reads cleanly afterwards.
	mustAppend(t, re, user("three"))
	again, _ := st.OpenFile(bg, path)
	if m, _, _ := again.BuildContext(); texts(m) != "U:one A:two U:three" {
		t.Errorf("after repair %q", texts(m))
	}

	// A corrupt line in the middle is skipped with a warning; unknown types are kept.
	p2 := filepath.Join(t.TempDir(), "x.jsonl")
	content := `{"type":"session","version":3,"id":"s2","timestamp":"2026-11-12T10:00:00.000Z","cwd":"/r"}` + "\n" +
		`{"type":"message","id":"e1","parentId":null,"timestamp":"2026-11-12T10:00:01.000Z","message":{"role":"user","id":"u","timestamp":1,"content":[{"type":"text","text":"a"}]}}` + "\n" +
		`not json at all` + "\n" +
		`{"type":"future_thing","id":"e2","parentId":"e1","timestamp":"2026-11-12T10:00:02.000Z","label":"v1"}` + "\n" +
		"\n"
	_ = os.WriteFile(p2, []byte(content), 0o600)
	s2, err := st.OpenFile(bg, p2)
	if err != nil {
		t.Fatal(err)
	}
	if w := Warnings(s2); len(w) != 1 || !strings.Contains(w[0], "line 3") {
		t.Errorf("warnings %v", w)
	}
	if es := s2.Entries(); len(es) != 2 || es[1].EntryType() != "future_thing" || s2.LeafID() != "e2" {
		t.Errorf("entries %v", es)
	}
}

func TestJSONLRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	st := NewJSONL(dir, Options{})
	for name, content := range map[string]string{
		"noheader.jsonl": `{"type":"message"}` + "\n",
		"future.jsonl":   `{"type":"session","version":9,"id":"f"}` + "\n",
		"v1.jsonl":       `{"type":"session","id":"old","timestamp":"2025-12-09T00:53:29.825Z","cwd":"/r"}` + "\n", // pi's v1 has no version
		"larpv1.jsonl":   `{"type":"session","version":1,"id":"old","cwd":"/r","createdAt":1}` + "\n",
		"empty.jsonl":    "",
	} {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte(content), 0o600)
		if _, err := st.OpenFile(bg, p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := st.OpenFile(bg, filepath.Join(dir, "missing.jsonl")); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	for _, bad := range []string{"", "a/b", "*"} {
		if _, err := st.Open(bg, bad); err == nil {
			t.Errorf("Open(%q) accepted", bad)
		}
	}
	if list, err := st.List(bg, contract.ListFilter{}); err != nil || len(list) != 0 {
		t.Errorf("list of empty store: %v %v", list, err)
	}
}

func TestCwdSlug(t *testing.T) {
	cases := map[string]string{
		"/Users/me/proj": "-Users-me-proj",
		`C:\code\my app`: "C--code-my-app",
		"/a/b.c/d_e":     "-a-b.c-d_e",
	}
	for in, want := range cases {
		if got := cwdSlug(in); got != want {
			t.Errorf("cwdSlug(%q) = %q, want %q", in, got, want)
		}
	}
	long := "/" + strings.Repeat("very-long-directory-name/", 10)
	a, b := cwdSlug(long), cwdSlug(long+"x")
	if len(a) > 80 || a == b {
		t.Errorf("long slugs %q %q", a, b)
	}
}

func TestDefaultHome(t *testing.T) {
	t.Setenv("LARP_HOME", "/custom/home")
	if h, err := DefaultHome(); err != nil || h != "/custom/home" {
		t.Errorf("%s %v", h, err)
	}
	t.Setenv("LARP_HOME", "")
	if h, err := DefaultHome(); err != nil || !strings.HasSuffix(h, ".larp") {
		t.Errorf("%s %v", h, err)
	}
}

func BenchmarkAppend10k(b *testing.B) {
	for b.Loop() {
		st := NewJSONL(b.TempDir(), Options{})
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		for i := range 10000 {
			if _, err := s.Append(bg, user(fmt.Sprint(i))); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func TestPerformance(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing test")
	}
	st := NewJSONL(t.TempDir(), Options{})
	s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
	start := time.Now()
	for i := range 10000 {
		mustAppend(t, s, user(fmt.Sprint(i)))
	}
	d := time.Since(start)
	t.Logf("10k appends: %s", d)
	if d > time.Second {
		t.Errorf("10k appends took %s", d)
	}
	// ~50 MB session: entries with 5 KB of text each.
	big := strings.Repeat("x", 5000)
	f, _ := os.OpenFile(Path(s), os.O_WRONLY|os.O_APPEND, 0)
	parent := s.LeafID()
	for i := range 10000 {
		id := fmt.Sprintf("b%05d", i)
		line, _ := json.Marshal(&contract.MessageEntry{
			EntryBase: contract.EntryBase{ID: id, ParentID: &parent, Timestamp: 1},
			Message:   &contract.UserMessage{ID: id, Content: contract.Blocks{&contract.TextBlock{Text: big}}},
		})
		_, _ = f.Write(append(line, '\n'))
		parent = id
	}
	_ = f.Close()
	start = time.Now()
	re, err := st.OpenFile(bg, Path(s))
	if err != nil {
		t.Fatal(err)
	}
	d = time.Since(start)
	t.Logf("open a ~50 MB session: %s", d)
	if d > 2*time.Second {
		t.Errorf("opening a ~50 MB session took %s", d)
	}
	if len(re.Entries()) != 20000 {
		t.Errorf("%d entries", len(re.Entries()))
	}
}

func TestOpenFileAndCancelledContexts(t *testing.T) {
	home := t.TempDir()
	st := NewJSONL(home, counterOpts())
	s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
	mustAppend(t, s, user("hi"))
	if p, ok := s.(interface{ Path() string }); !ok || p.Path() != Path(s) {
		t.Error("Path method")
	}
	re, err := st.OpenFile(bg, Path(s))
	if err != nil {
		t.Fatal(err)
	}
	if m, _, _ := re.BuildContext(); texts(m) != "U:hi" {
		t.Errorf("OpenFile context %q", texts(m))
	}
	if _, err := st.OpenFile(bg, filepath.Join(home, "missing.jsonl")); err == nil {
		t.Error("missing file opened")
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	stores(t, func(t *testing.T, st contract.SessionStore) {
		if _, err := st.Create(ctx, contract.CreateOptions{CWD: "/r"}); !errors.Is(err, context.Canceled) {
			t.Errorf("Create: %v", err)
		}
		if _, err := st.Open(ctx, "id001"); !errors.Is(err, context.Canceled) {
			t.Errorf("Open: %v", err)
		}
	})
	if _, err := st.OpenFile(ctx, Path(s)); !errors.Is(err, context.Canceled) {
		t.Errorf("OpenFile: %v", err)
	}
}

func TestForkNeedsAnEntry(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, user("hi"))
		if _, err := st.Fork(bg, s.Header().ID, ""); err == nil {
			t.Error("fork without an entry ID")
		}
		if _, err := st.Fork(bg, s.Header().ID, "nope"); err == nil {
			t.Error("fork at an unknown entry")
		}
	})
}

// parentRef is what a fork's header names as its parent: the parent's file for stored sessions
// (pi's convention), its ID for in-memory ones.
func parentRef(s contract.Session) string {
	if p := Path(s); p != "" {
		return p
	}
	return s.Header().ID
}

func sysEntry(ts int64, sections []contract.Section, tools ...string) *contract.MessageEntry {
	sm := &contract.SystemMessage{Timestamp: ts, Sections: sections}
	for _, n := range tools {
		sm.ToolsAdded = append(sm.ToolsAdded, contract.ToolSpec{Name: n, InputSchema: json.RawMessage(`{"type":"object"}`)})
	}
	return &contract.MessageEntry{Message: sm}
}

func sec(name, text string) contract.Section { return contract.Section{Name: name, Text: text} }

// roles lists the context's roles, with the text of summaries and system sections.
func roles(msgs contract.Messages) string {
	var out []string
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.SystemMessage:
			out = append(out, "sys["+m.Text()+"|"+toolNames(m)+"]")
		case *contract.CompactionSummaryMessage:
			out = append(out, "S:"+m.Summary)
		case *contract.BranchSummaryMessage:
			out = append(out, "B:"+m.Summary)
		case *contract.CustomMessage:
			out = append(out, "C:"+m.Content.Text())
		case *contract.UserMessage:
			out = append(out, "U:"+m.Content.Text())
		case *contract.AssistantMessage:
			out = append(out, "A:"+m.Content.Text())
		}
	}
	return strings.Join(out, " ")
}

func toolNames(m *contract.SystemMessage) string {
	var n []string
	for _, t := range m.ToolsAdded {
		n = append(n, t.Name)
	}
	return strings.Join(n, ",")
}

// pi's projection (session-manager.ts): a compaction entry becomes its system snapshot and the
// summary; system messages inside the kept range are folded into the snapshot and dropped; entries
// after the compaction keep their system patches.
func TestCompactionSnapshotsAndFoldsSystemMessages(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, sysEntry(1, []contract.Section{sec("base", "B1"), sec("env", "e1")}, "read"))
		mustAppend(t, s, user("old"))
		mustAppend(t, s, assistant("old answer"))
		kept := mustAppend(t, s, user("recent"))
		mustAppend(t, s, sysEntry(2, []contract.Section{sec("env", "e2")}, "bash")) // inside the kept range
		mustAppend(t, s, assistant("recent answer"))
		snap := &contract.SystemMessage{
			Timestamp: 1, Sections: []contract.Section{sec("base", "B1"), sec("env", "e2")},
			ToolsAdded: []contract.ToolSpec{{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)}, {Name: "bash", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		}
		mustAppend(t, s, &contract.CompactionEntry{Summary: "sum", FirstKeptEntryID: kept.Base().ID, TokensBefore: 50, SystemMessage: snap})
		mustAppend(t, s, sysEntry(3, []contract.Section{sec("env", "e3")})) // after: kept in place
		mustAppend(t, s, user("after"))
		msgs, _, _ := s.BuildContext()
		want := "sys[B1\n\ne2|read,bash] S:sum U:recent A:recent answer sys[e3|] U:after"
		if got := roles(msgs); got != want {
			t.Errorf("context\n got %s\nwant %s", got, want)
		}
		// The summary message is rebuilt from the entry: its ID, time and size.
		cs := msgs[1].(*contract.CompactionSummaryMessage)
		last := s.Entries()[6].(*contract.CompactionEntry)
		if cs.ID != last.ID || cs.TokensBefore != 50 || cs.Timestamp != last.Timestamp.Millis() {
			t.Errorf("summary message %+v", cs)
		}

		// Without a snapshot the system messages before the compaction are replayed.
		s2, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s2, sysEntry(1, []contract.Section{sec("base", "B1")}, "read"))
		k2 := mustAppend(t, s2, user("recent"))
		mustAppend(t, s2, sysEntry(2, []contract.Section{sec("base", "B2")}))
		mustAppend(t, s2, &contract.CompactionEntry{Summary: "sum", FirstKeptEntryID: k2.Base().ID})
		if m, _, _ := s2.BuildContext(); roles(m) != "sys[B2|read] S:sum U:recent" {
			t.Errorf("fallback replay: %s", roles(m))
		}
		// No system messages at all: no system message in the context.
		s3, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		k3 := mustAppend(t, s3, user("a"))
		mustAppend(t, s3, &contract.CompactionEntry{Summary: "sum", FirstKeptEntryID: k3.Base().ID})
		if m, _, _ := s3.BuildContext(); roles(m) != "S:sum U:a" {
			t.Errorf("no system state: %s", roles(m))
		}
	})
}

// Only the newest compaction contributes; an older one inside the kept range projects to nothing.
func TestLatestCompactionWins(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, user("one"))
		k1 := mustAppend(t, s, user("two"))
		mustAppend(t, s, &contract.CompactionEntry{Summary: "first", FirstKeptEntryID: k1.Base().ID})
		k2 := mustAppend(t, s, user("three"))
		mustAppend(t, s, assistant("answer"))
		mustAppend(t, s, &contract.CompactionEntry{Summary: "second", FirstKeptEntryID: k1.Base().ID}) // keeps back past the first
		mustAppend(t, s, user("four"))
		_ = k2
		if m, _, _ := s.BuildContext(); roles(m) != "S:second U:two U:three A:answer U:four" {
			t.Errorf("context %s", roles(m))
		}
	})
}

// custom_message and branch_summary entries are in the context; custom, label, usage, session_info,
// thinking_level_change, context_edit and branch entries are not.
func TestOtherEntriesProjection(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s, user("hi"))
		cm := mustAppend(t, s, &contract.CustomMessageEntry{CustomType: "note", Content: contract.Blocks{&contract.TextBlock{Text: "tabs"}}, Display: true})
		bs := mustAppend(t, s, &contract.BranchSummaryEntry{FromID: "x1", Summary: "tried regex"})
		mustAppend(t, s, &contract.BranchSummaryEntry{FromID: "x2"}) // empty summary: nothing
		mustAppend(t, s, &contract.CustomEntry{CustomType: "state", Data: json.RawMessage(`{}`)})
		mustAppend(t, s, &contract.LabelEntry{TargetID: "x", Label: "l"})
		mustAppend(t, s, &contract.UsageEntry{Kind: "k", Provider: "p", Model: "m"})
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "n"})
		mustAppend(t, s, &contract.ThinkingLevelChangeEntry{ThinkingLevel: "high"})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: "x"})
		msgs, _, _ := s.BuildContext()
		if got := roles(msgs); got != "U:hi C:tabs B:tried regex" {
			t.Errorf("context %s", got)
		}
		if c := msgs[1].(*contract.CustomMessage); c.ID != cm.Base().ID || !c.Display || c.CustomType != "note" {
			t.Errorf("custom message %+v", c)
		}
		if b := msgs[2].(*contract.BranchSummaryMessage); b.ID != bs.Base().ID || b.FromID == nil || *b.FromID != "x1" {
			t.Errorf("branch summary %+v", b)
		}
	})
}

// A message as pi writes it has no id: the session gives it its entry's, without touching the stored message.
func TestMessagesFromPiGetTheirEntryID(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		e := mustAppend(t, s, &contract.MessageEntry{Message: &contract.UserMessage{Timestamp: 5, Content: contract.Blocks{&contract.TextBlock{Text: "from pi"}}}})
		sys := mustAppend(t, s, sysEntry(1, []contract.Section{sec("base", "B")}))
		msgs, _, _ := s.BuildContext()
		if msgs[0].MessageID() != e.Base().ID {
			t.Errorf("projected id %q, want the entry's %q", msgs[0].MessageID(), e.Base().ID)
		}
		if e.(*contract.MessageEntry).Message.MessageID() != "" {
			t.Error("the stored message was modified")
		}
		if msgs[1].MessageID() != "" || sys.Base().ID == "" {
			t.Errorf("system messages carry no id, got %q", msgs[1].MessageID())
		}
	})
}

func blocksOf(text string) contract.Blocks { return contract.Blocks{&contract.TextBlock{Text: text}} }

// Context edits change what the model sees without touching the session (pi's context_edit).
func TestContextEdits(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		u1 := mustAppend(t, s, user("a long question"))
		a1 := mustAppend(t, s, assistant("a long answer", "c1"))
		r1 := mustAppend(t, s, result("c1"))
		u2 := mustAppend(t, s, user("second"))
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: u1.Base().ID, Replacement: &contract.ContextEditReplacement{Content: blocksOf("[elided]")}})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: r1.Base().ID}) // null: the result leaves the context
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: u2.Base().ID, Replacement: &contract.ContextEditReplacement{Content: blocksOf("v1")}})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: u2.Base().ID, Replacement: &contract.ContextEditReplacement{Content: blocksOf("v2")}}) // the latest wins
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: "no-such-entry"})
		msgs, _, _ := s.BuildContext()
		if got := texts(msgs); got != "U:[elided] A:a long answer U:v2" {
			t.Errorf("context %q", got)
		}
		// An assistant message keeps its tool calls unless the replacement can stand in for them, and a
		// replacement the role cannot carry is ignored.
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: a1.Base().ID, Replacement: &contract.ContextEditReplacement{Content: contract.Blocks{&contract.ImageBlock{MimeType: "image/png", Data: "AA=="}}}})
		msgs, _, _ = s.BuildContext()
		if am := msgs[1].(*contract.AssistantMessage); len(am.ToolCalls()) != 1 {
			t.Error("an image replaced an assistant message")
		}
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: a1.Base().ID, Replacement: &contract.ContextEditReplacement{Content: blocksOf("(shortened)")}})
		msgs, _, _ = s.BuildContext()
		if got := texts(msgs); got != "U:[elided] A:(shortened) U:v2" {
			t.Errorf("context after editing the assistant message %q", got)
		}
		// The stored entries are untouched.
		if um := s.Entries()[0].(*contract.MessageEntry).Message.(*contract.UserMessage); um.Content.Text() != "a long question" {
			t.Error("an edit modified the stored message")
		}
	})
}

// An edit of an entry the compaction dropped does nothing; an edit of a kept one still applies, and an edit
// never touches the compaction entry itself.
func TestContextEditsAndCompaction(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		old := mustAppend(t, s, user("old"))
		kept := mustAppend(t, s, user("kept"))
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: kept.Base().ID, Replacement: &contract.ContextEditReplacement{Content: blocksOf("kept (edited)")}})
		comp := mustAppend(t, s, &contract.CompactionEntry{Summary: "sum", FirstKeptEntryID: kept.Base().ID})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: old.Base().ID})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: comp.Base().ID}) // would drop the summary in pi's null case; ignored here
		mustAppend(t, s, user("after"))
		msgs, _, _ := s.BuildContext()
		if got := texts(msgs); got != "S:sum U:kept (edited) U:after" {
			t.Errorf("context %q", got)
		}
	})
}

// The model and thinking level are restored from the path, like pi's getSessionContextSettings.
func TestContextModelAndThinkingLevel(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		if c, _ := s.Context(); c.Model != nil || c.ThinkingLevel != "off" || len(c.Messages) != 0 {
			t.Errorf("empty session: %+v", c)
		}
		mustAppend(t, s, &contract.ModelChangeEntry{Provider: "anthropic", Model: "small"})
		mustAppend(t, s, &contract.ThinkingLevelChangeEntry{ThinkingLevel: "low"})
		mustAppend(t, s, user("hi"))
		a := &contract.AssistantMessage{ID: "a", Timestamp: 2, Provider: "openai", Model: "big", StopReason: contract.StopEndTurn, Content: blocksOf("ok")}
		mustAppend(t, s, &contract.MessageEntry{Message: a}) // a response from another model is the model in effect
		c, err := s.Context()
		if err != nil || c.Model == nil || c.Model.Provider != "openai" || c.Model.Model != "big" || c.ThinkingLevel != "low" {
			t.Errorf("context %+v (%v)", c, err)
		}
		mustAppend(t, s, &contract.ModelChangeEntry{Provider: "anthropic", Model: "small"})
		mustAppend(t, s, &contract.ThinkingLevelChangeEntry{ThinkingLevel: "high"})
		if c, _ := s.Context(); c.Model.Model != "small" || c.ThinkingLevel != "high" {
			t.Errorf("after the changes %+v", c)
		}
		// BuildContext agrees with Context.
		msgs, model, _ := s.BuildContext()
		if c, _ := s.Context(); texts(msgs) != texts(c.Messages) || *model != *c.Model {
			t.Error("BuildContext and Context disagree")
		}
		// A branch has its own model and level: the settings follow the path, not the file.
		first := s.Entries()[0] // the first model_change, before any level was set
		if err := s.BranchFrom(bg, first.Base().ID); err != nil {
			t.Fatal(err)
		}
		if c, _ := s.Context(); c.Model.Model != "small" || c.ThinkingLevel != "off" {
			t.Errorf("on the branch %+v", c)
		}
	})
}

// As in pi, the latest session_info decides the name, and an empty one clears it.
func TestSessionNameIsTheLatestAndEmptyClears(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/n"})
		mustAppend(t, s, user("hi"))
		name := func() string {
			list, err := st.List(bg, contract.ListFilter{CWD: "/n"})
			if err != nil || len(list) != 1 {
				t.Fatalf("list %v %v", list, err)
			}
			return list[0].Name
		}
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "first"})
		mustAppend(t, s, &contract.SessionInfoEntry{Name: "  second  "})
		if got := name(); got != "second" {
			t.Errorf("name %q", got)
		}
		mustAppend(t, s, &contract.SessionInfoEntry{})
		if got := name(); got != "" {
			t.Errorf("an empty session_info must clear the name, got %q", got)
		}
	})
}

// A context edit with a summary projects as a compaction summary message in the target's place;
// the rest of the run is left out by edits with no replacement. Both stores, and a reload.
func TestContextEditWithSummary(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		u1 := mustAppend(t, s, user("first"))
		a1 := mustAppend(t, s, assistant("answer", "c1"))
		r1 := mustAppend(t, s, result("c1"))
		mustAppend(t, s, user("last"))
		edit := mustAppend(t, s, &contract.ContextEditEntry{TargetID: a1.Base().ID, Replacement: &contract.ContextEditReplacement{
			Content: blocksOf("framed summary"), Summary: "what happened", TokensBefore: 321,
		}})
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: r1.Base().ID})
		msgs, _, _ := s.BuildContext()
		if got := texts(msgs); got != "U:first S:what happened U:last" {
			t.Fatalf("context %q", got)
		}
		sm := msgs[1].(*contract.CompactionSummaryMessage)
		if sm.ID != a1.Base().ID || sm.TokensBefore != 321 || sm.Timestamp != edit.Base().Timestamp.Millis() {
			t.Errorf("summary message %+v", sm)
		}
		// The summary can itself be dropped or replaced later: the latest edit of the target wins.
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: a1.Base().ID})
		msgs, _, _ = s.BuildContext()
		if got := texts(msgs); got != "U:first U:last" {
			t.Errorf("after dropping the summary: %q", got)
		}
		_ = u1
	})
}

// The summary replacement is written with its larp fields and still has the plain content pi reads.
func TestContextEditSummaryJSON(t *testing.T) {
	e := &contract.ContextEditEntry{TargetID: "t", Replacement: &contract.ContextEditReplacement{Content: blocksOf("framed"), Summary: "s", TokensBefore: 9}}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"replacement":{"content":[{"type":"text","text":"framed"}],"summary":"s","tokensBefore":9}`) {
		t.Errorf("%s", data)
	}
	back, err := contract.UnmarshalEntry(data)
	if err != nil {
		t.Fatal(err)
	}
	if r := back.(*contract.ContextEditEntry).Replacement; r.Summary != "s" || r.TokensBefore != 9 || r.Content.Text() != "framed" {
		t.Errorf("%+v", r)
	}
	// A plain edit has neither field.
	plain, _ := json.Marshal(&contract.ContextEditEntry{TargetID: "t", Replacement: &contract.ContextEditReplacement{Content: blocksOf("x")}})
	if strings.Contains(string(plain), "summary") || strings.Contains(string(plain), "tokensBefore") {
		t.Errorf("%s", plain)
	}
}

// Messages written by pi carry no ID: each role gets its entry's, and edits reach every role that can
// carry the replacement.
func TestEntryIDsAndEditsForEveryRole(t *testing.T) {
	stores(t, func(t *testing.T, st contract.SessionStore) {
		s, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		msgs := []contract.Message{
			&contract.UserMessage{Timestamp: 1, Content: blocksOf("u")},
			&contract.AssistantMessage{Timestamp: 2, Content: blocksOf("a"), StopReason: contract.StopEndTurn},
			&contract.ToolResultMessage{Timestamp: 3, ToolCallID: "c", ToolName: "t", Content: blocksOf("r")},
			&contract.BashExecutionMessage{Command: "ls", Output: "x", Timestamp: 4},
			&contract.BranchSummaryMessage{Summary: "branch", Timestamp: 5},
			&contract.CompactionSummaryMessage{Summary: "compacted", Timestamp: 6},
			&contract.CustomMessage{CustomType: "note", Content: blocksOf("c"), Display: true, Timestamp: 7},
		}
		var ids []string
		for _, m := range msgs {
			e := mustAppend(t, s, &contract.MessageEntry{Message: m})
			ids = append(ids, e.Base().ID)
		}
		got, _, _ := s.BuildContext()
		if len(got) != len(msgs) {
			t.Fatalf("%d messages", len(got))
		}
		for i, m := range got {
			if m.MessageID() != ids[i] {
				t.Errorf("message %d (%s) has id %q, want its entry's %q", i, m.Role(), m.MessageID(), ids[i])
			}
		}
		// A replacement reaches the roles that carry content; the others are left alone.
		for _, id := range ids {
			mustAppend(t, s, &contract.ContextEditEntry{TargetID: id, Replacement: &contract.ContextEditReplacement{Content: blocksOf("EDITED")}})
		}
		got, _, _ = s.BuildContext()
		edited := 0
		for _, m := range got {
			switch m := m.(type) {
			case *contract.UserMessage:
				edited += btoi(m.Content.Text() == "EDITED")
			case *contract.AssistantMessage:
				edited += btoi(m.Content.Text() == "EDITED")
			case *contract.ToolResultMessage:
				edited += btoi(m.Content.Text() == "EDITED")
			case *contract.CustomMessage:
				edited += btoi(m.Content.Text() == "EDITED")
			case *contract.BashExecutionMessage:
				if m.Output != "x" {
					t.Error("a bash execution was edited")
				}
			case *contract.BranchSummaryMessage:
				if m.Summary != "branch" {
					t.Error("a branch summary was edited")
				}
			case *contract.CompactionSummaryMessage:
				if m.Summary != "compacted" {
					t.Error("a compaction summary was edited")
				}
			}
		}
		if edited != 4 {
			t.Errorf("%d messages were edited, want 4 (user, assistant, tool result, custom)", edited)
		}
		// Each role refuses the blocks it cannot carry.
		img := contract.Blocks{&contract.ImageBlock{MimeType: "image/png", Data: "AA=="}}
		call := contract.Blocks{&contract.ToolCallBlock{ID: "x", Name: "t", Args: json.RawMessage(`{}`)}}
		for _, id := range []string{ids[0], ids[2], ids[6]} { // user, tool result, custom: no tool calls
			mustAppend(t, s, &contract.ContextEditEntry{TargetID: id, Replacement: &contract.ContextEditReplacement{Content: call}})
		}
		mustAppend(t, s, &contract.ContextEditEntry{TargetID: ids[1], Replacement: &contract.ContextEditReplacement{Content: img}}) // assistant: no images
		got, _, _ = s.BuildContext()
		for _, m := range got {
			var content contract.Blocks
			switch m := m.(type) {
			case *contract.UserMessage:
				content = m.Content
			case *contract.ToolResultMessage:
				content = m.Content
			case *contract.CustomMessage:
				content = m.Content
			case *contract.AssistantMessage:
				content = m.Content
			default:
				continue
			}
			// The latest edit of an entry wins; one the role cannot carry leaves the original.
			want := map[contract.Role]string{contract.RoleUser: "u", contract.RoleAssistant: "a", contract.RoleToolResult: "r", contract.RoleCustom: "c"}[m.Role()]
			if content.Text() != want || len(content) != 1 {
				t.Errorf("%s took blocks it cannot carry: %+v", m.Role(), content)
			}
		}
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
