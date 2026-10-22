package builtin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func findArgs(pattern, extra string) string { return `{"pattern":` + mustJSON(pattern) + extra + `}` }

func TestFindBothBackendsAgree(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		searchTree(te)
		te.write("src/deep/c_test.go", "x")
		te.write("web/app.tsx", "x")
		te.write("web/lib.ts", "x")
		f := FindWith(b)
		cases := []struct{ pattern, extra, want string }{
			{"*.go", "", "main.go\nsrc/a.go\nsrc/deep/c_test.go"},
			{"**/*_test.go", "", "src/deep/c_test.go"},
			{"src/**", "", "src/a.go\nsrc/b.ts\nsrc/deep/c_test.go"},
			{"*.{ts,tsx}", "", "src/b.ts\nweb/app.tsx\nweb/lib.ts"},
			{"*.go", `,"path":"src"`, "src/a.go\nsrc/deep/c_test.go"},
			{"deep/*.go", `,"path":"src"`, "src/deep/c_test.go"},
			{"*.log", "", "keep.log"},
			{"*.rs", "", "No files found."},
		}
		for _, c := range cases {
			res := te.call(f, findArgs(c.pattern, c.extra))
			if res.IsError || res.Content.Text() != c.want {
				t.Errorf("%s %s:\ngot:\n%s\nwant:\n%s", c.pattern, c.extra, res.Content.Text(), c.want)
			}
		}
		if d := details[FindDetails](t, te.call(f, findArgs("*.go", ""))); d.Count != 3 || d.Backend != b || d.Truncated {
			t.Errorf("details %+v", d)
		}
	})
}

func TestFindLimitAndErrors(t *testing.T) {
	backends(t, func(t *testing.T, b Backend) {
		te := newEnv(t)
		for i := range 12 {
			te.write(fmt.Sprintf("f%02d.txt", i), "")
		}
		res := te.call(FindWith(b), findArgs("*.txt", `,"limit":5`))
		if !strings.HasSuffix(res.Content.Text(), "[5 of 12 files shown; narrow the pattern or path]") || !strings.HasPrefix(res.Content.Text(), "f00.txt\n") {
			t.Errorf("%q", res.Content.Text())
		}
		if d := details[FindDetails](t, res); !d.Truncated || d.Total != 12 || d.Count != 5 {
			t.Errorf("details %+v", d)
		}
		for args, want := range map[string]string{
			findArgs("*.txt", `,"path":"nope"`):    "Directory not found",
			findArgs("*.txt", `,"path":"f00.txt"`): "is a file",
			findArgs("[", ""):                      "Invalid glob",
		} {
			if r := te.call(FindWith(b), args); !r.IsError || !strings.Contains(r.Content.Text(), want) {
				t.Errorf("%s: %q", args, r.Content.Text())
			}
		}
	})
	if c := Find().Concurrency(json.RawMessage(findArgs("x", "")), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("%+v", c)
	}
}
