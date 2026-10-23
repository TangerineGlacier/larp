//go:build windows

package builtin

import "testing"

func TestRelInsideWindowsPaths(t *testing.T) {
	cases := []struct {
		root, p string
		inside  bool
	}{
		{`\\server\share\proj`, `\\server\share\proj\a.go`, true},
		{`\\server\share\proj`, `\\SERVER\Share\Proj\sub\b.go`, true},
		{`\\server\share\proj`, `\\server\share\other\a.go`, false},
		{`\\server\share\proj`, `\\server\share\project\a.go`, false},
		{`\\server\share\proj`, `C:\proj\a.go`, false},
		{`C:\Work`, `c:\work\x.go`, true},
		{`C:\Work`, `D:\Work\x.go`, false},
		{`C:\Work`, `C:\Work`, true},
	}
	for _, c := range cases {
		if _, ok := relInside(c.root, c.p); ok != c.inside {
			t.Errorf("relInside(%q, %q) = %v, want %v", c.root, c.p, ok, c.inside)
		}
	}
}
