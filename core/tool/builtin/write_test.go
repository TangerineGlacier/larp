package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
)

func writeArgs(path, content string) string {
	return `{"path":` + mustJSON(path) + `,"content":` + mustJSON(content) + `}`
}

func TestWriteCreatesWithParents(t *testing.T) {
	te := newEnv(t)
	res := te.call(Write(Options{}), writeArgs("src/pkg/new.go", "package pkg\n\nfunc F() {}\n"))
	if res.IsError || res.Content.Text() != "Created src/pkg/new.go: 25 bytes, 3 lines." {
		t.Fatalf("%q", res.Content.Text())
	}
	if te.readFile("src/pkg/new.go") != "package pkg\n\nfunc F() {}\n" {
		t.Error("content mismatch")
	}
	d := details[WriteDetails](t, res)
	if !d.Created || d.Bytes != 25 || d.Lines != 3 || d.Path != "src/pkg/new.go" {
		t.Errorf("details %+v", d)
	}
}

func TestWriteKeepsContentExactly(t *testing.T) {
	te := newEnv(t)
	for name, content := range map[string]string{
		"crlf.txt":  "a\r\nb\r\n",
		"bom.txt":   "\ufeffx",
		"empty.txt": "",
		"nonl.txt":  "no newline",
		"uni.txt":   "日本語 🚀",
	} {
		if res := te.call(Write(Options{}), writeArgs(name, content)); res.IsError {
			t.Fatalf("%s: %q", name, res.Content.Text())
		}
		if got := te.readFile(name); got != content {
			t.Errorf("%s: wrote %q, want %q", name, got, content)
		}
	}
}

func TestWriteOverwriteRequiresRead(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "original")
	res := te.call(Write(Options{}), writeArgs("a.txt", "new"))
	if !res.IsError || !strings.Contains(res.Content.Text(), "have not read it") || te.readFile("a.txt") != "original" {
		t.Fatalf("blind overwrite: %q", res.Content.Text())
	}
	te.call(Read(), readArgs("a.txt", ""))
	res = te.call(Write(Options{}), writeArgs("a.txt", "new"))
	if res.IsError || !strings.HasPrefix(res.Content.Text(), "Wrote a.txt") || te.readFile("a.txt") != "new" {
		t.Fatalf("overwrite after read: %q", res.Content.Text())
	}
	if details[WriteDetails](t, res).Created {
		t.Error("overwrite reported as created")
	}
	// The agent's own write counts as seen: a second write needs no re-read.
	if res := te.call(Write(Options{}), writeArgs("a.txt", "newer")); res.IsError {
		t.Errorf("second write: %q", res.Content.Text())
	}
	te.write("b.txt", "x")
	if res := te.call(Write(Options{AllowBlindOverwrite: true}), writeArgs("b.txt", "y")); res.IsError {
		t.Errorf("AllowBlindOverwrite: %q", res.Content.Text())
	}
	te.tc.Files = nil
	te.write("c.txt", "x")
	if res := te.call(Write(Options{}), writeArgs("c.txt", "y")); res.IsError {
		t.Errorf("no tracker: %q", res.Content.Text())
	}
}

func TestWriteRefusesStaleFile(t *testing.T) {
	te := newEnv(t)
	te.write("a.txt", "v1")
	te.call(Read(), readArgs("a.txt", ""))
	te.write("a.txt", "someone else changed this") // external change after the read
	res := te.call(Write(Options{}), writeArgs("a.txt", "agent version"))
	if !res.IsError || !strings.Contains(res.Content.Text(), "changed on disk") || te.readFile("a.txt") != "someone else changed this" {
		t.Errorf("stale write: %q", res.Content.Text())
	}
}

func TestWriteOutsideCWD(t *testing.T) {
	te := newEnv(t)
	other := newEnv(t)
	target := other.path("out.txt")
	res := te.call(Write(Options{}), writeArgs(target, "x"))
	if !res.IsError || !strings.Contains(res.Content.Text(), "outside the working directory") {
		t.Errorf("outside write: %q", res.Content.Text())
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("file written outside cwd")
	}
	if res := te.call(Write(Options{}), writeArgs("../escape.txt", "x")); !res.IsError {
		t.Error("../ escape allowed")
	}
	if res := te.call(Write(Options{AllowWritesOutsideCWD: true}), writeArgs(target, "x")); res.IsError {
		t.Errorf("allowed outside write: %q", res.Content.Text())
	}
}

func TestWriteSymlinkEscape(t *testing.T) {
	te := newEnv(t)
	outside := newEnv(t)
	if err := os.Symlink(outside.dir, te.path("link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	res := te.call(Write(Options{}), writeArgs("link/pwned.txt", "x"))
	if !res.IsError || !strings.Contains(res.Content.Text(), "outside the working directory") {
		t.Errorf("symlink escape: %q", res.Content.Text())
	}
	if _, err := os.Stat(filepath.Join(outside.dir, "pwned.txt")); err == nil {
		t.Error("wrote through a symlink to outside the cwd")
	}
}

func TestWriteRefusesDirectoryAndBadPath(t *testing.T) {
	te := newEnv(t)
	te.write("d/x", "x")
	if res := te.call(Write(Options{}), writeArgs("d", "x")); !res.IsError || !strings.Contains(res.Content.Text(), "is a directory") {
		t.Errorf("directory: %q", res.Content.Text())
	}
	if res := te.call(Write(Options{}), writeArgs("", "x")); !res.IsError {
		t.Error("empty path accepted")
	}
	if res := te.call(Write(Options{}), `{"path":"a"}`); !res.IsError {
		t.Error("missing content accepted")
	}
}

func TestWriteConcurrencyKeyedOnRealPath(t *testing.T) {
	te := newEnv(t)
	te.write("real.txt", "x")
	if err := os.Symlink(te.path("real.txt"), te.path("alias.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	w := Write(Options{})
	a := w.Concurrency(json.RawMessage(writeArgs("real.txt", "")), te.tc)
	b := w.Concurrency(json.RawMessage(writeArgs("alias.txt", "")), te.tc)
	if a.Mode != contract.ConcurrencyKeyed || len(a.Keys) != 1 || a.Keys[0] != b.Keys[0] {
		t.Errorf("keys %+v vs %+v", a, b)
	}
	te.tc.Env = nil
	if c := w.Concurrency(json.RawMessage(writeArgs("x", "")), te.tc); c.Mode != contract.ConcurrencyExclusive {
		t.Errorf("unresolvable path should be exclusive: %+v", c)
	}
}

// TestWriteThroughAnotherSpellingOfCWD covers a working directory reached through a
// symlink, like /var -> /private/var on macOS: a path spelled through either name is
// inside, and an escape is still refused.
func TestWriteThroughAnotherSpellingOfCWD(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err) // Windows without developer mode
	}
	env, err := execenv.NewLocal(link)
	if err != nil {
		t.Fatal(err)
	}
	tc := &contract.ToolContext{CWD: link, Env: env, Files: execenv.NewTracker()}
	for _, p := range []string{"a.txt", filepath.Join(link, "b.txt"), filepath.Join(real, "c.txt")} {
		res, err := Write(Options{}).Execute(context.Background(), json.RawMessage(`{"path":`+mustJSON(p)+`,"content":"x"}`), tc)
		if err != nil || res.IsError {
			t.Errorf("write %s: %q %v", p, res.Content.Text(), err)
		}
	}
	res, _ := Write(Options{}).Execute(context.Background(), json.RawMessage(`{"path":`+mustJSON(filepath.Join(base, "out.txt"))+`,"content":"x"}`), tc)
	if !res.IsError || !strings.Contains(res.Content.Text(), "outside the working directory") {
		t.Errorf("escape: %q", res.Content.Text())
	}
}
