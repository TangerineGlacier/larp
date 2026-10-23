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

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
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
		if h.Type != "session" || h.Version != 1 || h.CWD != "/repo" || h.ID == "" || s.LeafID() != "" {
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
		mustAppend(t, s, &contract.MetadataEntry{Key: "name", Value: json.RawMessage(`"demo"`)})
		mustAppend(t, s, &contract.CustomEntry{Namespace: "ext", Data: json.RawMessage(`{}`)})
		mustAppend(t, s, assistant("done"))
		msgs, model, err := s.BuildContext()
		if err != nil || texts(msgs) != "U:hi A:calling R:c1 A:done" {
			t.Errorf("context %q %v", texts(msgs), err)
		}
		if model == nil || model.Model != "big" {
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
		summary := &contract.UserMessage{ID: "sum", Timestamp: 9, Content: contract.Blocks{&contract.TextBlock{Text: "summary"}}, Origin: contract.OriginCompactionSummary}
		mustAppend(t, s, &contract.CompactionEntry{Summary: summary, FirstKeptEntryID: kept.Base().ID, TokensBefore: 100, TokensAfter: 40, Compactor: "digest"})
		mustAppend(t, s, user("after"))
		msgs, _, _ := s.BuildContext()
		if texts(msgs) != "U:summary U:recent A:recent answer U:after" {
			t.Errorf("compacted context %q", texts(msgs))
		}
		if len(s.Entries()) != 6 {
			t.Error("compaction must keep the full history")
		}
		// A compaction whose kept entry is not on the path keeps only what follows it.
		s2, _ := st.Create(bg, contract.CreateOptions{CWD: "/r"})
		mustAppend(t, s2, user("x"))
		mustAppend(t, s2, &contract.CompactionEntry{Summary: summary, FirstKeptEntryID: "elsewhere"})
		mustAppend(t, s2, user("y"))
		if m, _, _ := s2.BuildContext(); texts(m) != "U:summary U:y" {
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
		mustAppend(t, s, &contract.MetadataEntry{Key: "name", Value: json.RawMessage(`"my session"`)})
		other, _ := st.Create(bg, contract.CreateOptions{CWD: "/repo/b"})
		mustAppend(t, other, user("elsewhere"))

		f, err := st.Fork(bg, s.Header().ID, a.Base().ID)
		if err != nil {
			t.Fatal(err)
		}
		fh := f.Header()
		if fh.ParentSessionID != s.Header().ID || fh.ForkedFromEntryID != a.Base().ID || fh.CWD != "/repo/a" || fh.ID == s.Header().ID {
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
	if len(lines) != 3 || !strings.HasPrefix(lines[0], `{"type":"session","version":1,"id":"id001"`) || !strings.HasPrefix(lines[1], `{"type":"message","id":"id002","parentId":null`) {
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
	content := `{"type":"session","version":1,"id":"s2","cwd":"/r","createdAt":1}` + "\n" +
		`{"type":"message","id":"e1","parentId":null,"timestamp":1,"message":{"role":"user","id":"u","timestamp":1,"content":[{"type":"text","text":"a"}]}}` + "\n" +
		`not json at all` + "\n" +
		`{"type":"label","id":"e2","parentId":"e1","timestamp":2,"label":"v1"}` + "\n" +
		"\n"
	_ = os.WriteFile(p2, []byte(content), 0o600)
	s2, err := st.OpenFile(bg, p2)
	if err != nil {
		t.Fatal(err)
	}
	if w := Warnings(s2); len(w) != 1 || !strings.Contains(w[0], "line 3") {
		t.Errorf("warnings %v", w)
	}
	if es := s2.Entries(); len(es) != 2 || es[1].EntryType() != "label" || s2.LeafID() != "e2" {
		t.Errorf("entries %v", es)
	}
}

func TestJSONLRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	st := NewJSONL(dir, Options{})
	for name, content := range map[string]string{
		"noheader.jsonl": `{"type":"message"}` + "\n",
		"future.jsonl":   `{"type":"session","version":9,"id":"f"}` + "\n",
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
