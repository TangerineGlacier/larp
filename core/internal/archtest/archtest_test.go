package archtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestModuleRespectsArchitecture applies every import rule to the real module.
func TestModuleRespectsArchitecture(t *testing.T) {
	pkgs := listPackages(t)
	if len(pkgs) < 10 {
		t.Fatalf("go list returned only %d packages; is the module layout intact?", len(pkgs))
	}
	for _, p := range pkgs {
		for _, v := range CheckPackage(p) {
			t.Error(v.String())
		}
	}
}

// TestExportedAPIHasNoAny parses every non-test, non-main Go file in the module.
func TestExportedAPIHasNoAny(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
	files := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "testdata" || name == "cmd" || name == "examples" || (strings.HasPrefix(name, ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files++
		for _, msg := range CheckNoAny(fset, f) {
			t.Error(msg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no Go files scanned")
	}
}

func TestEverySkipHasAReason(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
	files := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || (strings.HasPrefix(d.Name(), ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files++
		for _, msg := range CheckSkipReasons(fset, f) {
			t.Error(msg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no test files scanned")
	}
}

func TestCheckSkipReasons(t *testing.T) {
	src := `package p
func TestA(t *testing.T) { t.Skip("no git") }
func TestB(t *testing.T) { t.Skip() }
func TestC(t *testing.T) { t.SkipNow() }
func TestD(t *testing.T) { t.Skipf("x %d", 1); other.Skip() }
func FuzzE(f *testing.F) { f.Fuzz(func(t *testing.T, s string) { t.Skip() }) }
var x = 1
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := CheckSkipReasons(fset, f)
	if len(got) != 3 || !strings.Contains(got[0], "p_test.go:3") || !strings.Contains(got[1], "SkipNow") || !strings.Contains(got[2], ":5:") {
		t.Errorf("findings %q", got)
	}
}

func TestRules(t *testing.T) {
	m := func(rel string) string { return Module + "/" + rel }
	tests := []struct {
		name     string
		pkg      Package
		wantRule string // "" = no violation
	}{
		{"contract stdlib ok", Package{ImportPath: m("contract"), Imports: []string{"encoding/json", "context"}}, ""},
		{"contract third party", Package{ImportPath: m("contract"), Imports: []string{"github.com/spf13/cobra"}}, "contract-stdlib-only"},
		{"tool imports os", Package{ImportPath: m("tool/builtin"), Imports: []string{"os"}}, "tools-no-os"},
		{"tool imports os/exec", Package{ImportPath: m("tool"), Imports: []string{"os/exec"}}, "tools-no-os"},
		{"tool imports syscall", Package{ImportPath: m("tool/builtin"), Imports: []string{"syscall"}}, "tools-no-os"},
		{"tool imports io/fs ok", Package{ImportPath: m("tool/builtin"), Imports: []string{"io/fs", m("tool"), m("contract")}}, ""},
		{"engine depends on charm", Package{ImportPath: m("agent"), Deps: []string{"charm.land/lipgloss/v2"}}, "engine-no-charm"},
		{"teabridge may use charm", Package{ImportPath: m("teabridge"), Deps: []string{"charm.land/bubbletea/v2"}}, ""},
		{"example may use charm", Package{ImportPath: m("examples/minimal"), Deps: []string{"charm.land/lipgloss/v2"}}, ""},
		{"agent imports bifrost", Package{ImportPath: m("agent"), Imports: []string{"github.com/maximhq/bifrost/core/schemas"}}, "bifrost-only-in-bifrostx"},
		{"bifrostx may import bifrost", Package{ImportPath: m("bifrostx"), Imports: []string{"github.com/maximhq/bifrost/core", m("contract")}}, ""},
		{"upward import", Package{ImportPath: m("tool"), Imports: []string{m("agent")}}, "layering"},
		{"decide hook imports settings", Package{ImportPath: m("decide/route"), Imports: []string{m("settings")}}, "layering"},
		{"decide hook imports session", Package{ImportPath: m("decide/context"), Imports: []string{m("session")}}, "layering"},
		{"decide hook uses classify", Package{ImportPath: m("decide/permission"), Imports: []string{m("decide/classify"), m("decide/policy"), m("contract")}}, ""},
		{"decide wires hooks", Package{ImportPath: m("decide"), Imports: []string{m("decide/permission"), m("decide/route")}}, ""},
		{"classify imports policy ok", Package{ImportPath: m("decide/classify"), Imports: []string{m("decide/policy")}}, ""},
		{"sideways import", Package{ImportPath: m("session"), Imports: []string{m("prompt")}}, "layering"},
		{"downward import ok", Package{ImportPath: m("agent"), Imports: []string{m("tool"), m("event"), m("contract")}}, ""},
		{"contract imports core", Package{ImportPath: m("contract"), Imports: []string{m("event")}}, "layering"},
		{"unknown package", Package{ImportPath: m("mystery")}, "layering"},
		{"outside module ignored", Package{ImportPath: "example.com/x", Imports: []string{"os"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckPackage(tt.pkg)
			if tt.wantRule == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected violations: %v", got)
				}
				return
			}
			for _, v := range got {
				if v.Rule == tt.wantRule {
					return
				}
			}
			t.Fatalf("want a %q violation, got %v", tt.wantRule, got)
		})
	}
}

func TestRankLongestPrefix(t *testing.T) {
	cases := map[string]int{
		"contract": 0, "tool": 2, "tool/builtin": 3, "internal/textedit": 1,
		"internal/archtest": 7, "cmd/larp-rpc": 7, "agent": 4,
		"decide": 4, "decide/policy": 1, "decide/classify": 2, "decide/decisionlog": 2,
		"decide/permission": 3, "decide/route": 3, "decide/context": 3, "decide/tools": 3,
		"internal/bashparse": 1,
	}
	for path, want := range cases {
		got, ok := Rank(path)
		if !ok || got != want {
			t.Errorf("Rank(%q) = %d, %v; want %d", path, got, ok, want)
		}
	}
	if _, ok := Rank("toolbox"); ok {
		t.Error(`Rank("toolbox") matched "tool"; prefixes must match whole path elements`)
	}
}

func TestCheckNoAny(t *testing.T) {
	const src = `package p

type Number interface{ ~int | ~float64 }

func Sum[T Number](xs []T) T { var s T; return s }          // ok: constraint
func Map[T any, U any](xs []T, f func(T) U) []U { return nil } // ok: constraints only
func Bad(v any) {}                                             // flagged
func BadResult() interface{} { return nil }                    // flagged
func unexported(v any) {}                                      // ok: not exported

type S struct {
	Name  string
	Value any            // flagged
	hidden interface{}   // ok: unexported field
	Fn    func(x any)    // flagged
}

type I interface {
	Get() any            // flagged
	Embedded
}

type Embedded interface{ M() }

type Alias = any          // flagged

type t struct{}

func (t) Exported(v any) {} // ok: unexported receiver

var Global any // flagged
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := CheckNoAny(fset, f)
	wantLines := []string{"p.go:7:", "p.go:8:", "p.go:13:", "p.go:15:", "p.go:19:", "p.go:25:", "p.go:31:"}
	if len(got) != len(wantLines) {
		t.Fatalf("got %d findings, want %d:\n%s", len(got), len(wantLines), strings.Join(got, "\n"))
	}
	for i, w := range wantLines {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("finding %d = %q, want prefix %q", i, got[i], w)
		}
	}
}

func TestIsStdlib(t *testing.T) {
	for path, want := range map[string]bool{
		"os": true, "encoding/json": true, "charm.land/log/v2": false, "github.com/x/y": false,
	} {
		if got := IsStdlib(path); got != want {
			t.Errorf("IsStdlib(%q) = %v", path, got)
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", Module).Output()
	if err != nil {
		t.Fatalf("go list -m: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func listPackages(t *testing.T) []Package {
	t.Helper()
	cmd := exec.Command("go", "list", "-json=ImportPath,Imports,Deps", Module+"/...")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	var pkgs []Package
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p Package
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}
