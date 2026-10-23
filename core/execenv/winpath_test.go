package execenv

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
)

func TestTrimWindowsPrefix(t *testing.T) {
	cases := map[string]string{
		`\\?\C:\work\a.go`:       `C:\work\a.go`,
		`\\?\c:\x`:               `c:\x`,
		`\\?\UNC\server\share\a`: `\\server\share\a`,
		`\\?\unc\server\share`:   `\\server\share`,
		`//?/C:/work`:            `C:/work`,
		`\\server\share\a`:       `\\server\share\a`,
		`C:\plain`:               `C:\plain`,
		`/usr/local`:             `/usr/local`,
		`\\?\Volume{1234}\x`:     `\\?\Volume{1234}\x`, // volume GUID paths have no plain form
		`\\?\`:                   `\\?\`,
	}
	for in, want := range cases {
		if got := trimWindowsPrefix(in); got != want {
			t.Errorf("trimWindowsPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestLongPaths exercises a path longer than Windows' classic 260-character MAX_PATH.
// Go handles long absolute paths on Windows itself; this checks the env keeps them
// working end to end on every OS.
func TestLongPaths(t *testing.T) {
	l, dir := newLocal(t)
	ctx := context.Background()
	deep := dir
	for i := range 6 {
		deep = filepath.Join(deep, strings.Repeat(string(rune('a'+i)), 60))
	}
	file := filepath.Join(deep, "file.txt")
	if len(file) <= 300 {
		t.Fatalf("path only %d characters", len(file))
	}
	if err := l.MkdirAll(ctx, deep); err != nil {
		t.Fatal(err)
	}
	if err := l.WriteFile(ctx, file, []byte("deep"), contract.WriteOptions{Atomic: true}); err != nil {
		t.Fatal(err)
	}
	if b, err := l.ReadFile(ctx, file); err != nil || string(b) != "deep" {
		t.Fatalf("read %q %v", b, err)
	}
	if st, err := l.Stat(ctx, file); err != nil || st == nil || st.Size != 4 {
		t.Fatalf("stat %+v %v", st, err)
	}
	real, err := l.Realpath(ctx, file)
	if err != nil || !strings.EqualFold(real, file) {
		t.Fatalf("realpath %q %v", real, err)
	}
	if entries, err := l.ReadDir(ctx, deep); err != nil || len(entries) != 1 {
		t.Fatalf("readdir %v %v", entries, err)
	}
}
