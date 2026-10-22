package builtin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/tool"
)

func readArgs(path string, extra string) string {
	return fmt.Sprintf(`{"path":%s%s}`, mustJSON(path), extra)
}

func TestReadNumbersLines(t *testing.T) {
	te := newEnv(t)
	te.write("a.go", "package a\n\nfunc A() {}\n")
	res := te.call(Read(), readArgs("a.go", ""))
	want := "     1\tpackage a\n     2\t\n     3\tfunc A() {}"
	if res.IsError || res.Content.Text() != want {
		t.Fatalf("got %q (err %v)", res.Content.Text(), res.IsError)
	}
	d := details[ReadDetails](t, res)
	if d.Path != "a.go" || d.TotalLines != 3 || d.StartLine != 1 || d.EndLine != 3 || d.Truncated {
		t.Errorf("details %+v", d)
	}
	if spec := Read().Spec(); spec.Name != "read" || !strings.Contains(spec.Description, "offset") {
		t.Errorf("spec %+v", spec)
	}
}

func TestReadOffsetLimitAndContinuationNote(t *testing.T) {
	te := newEnv(t)
	var sb strings.Builder
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&sb, "l%d\n", i)
	}
	te.write("f.txt", sb.String())
	res := te.call(Read(), readArgs("f.txt", `,"offset":4,"limit":3`))
	want := "     4\tl4\n     5\tl5\n     6\tl6\n\n[Showing lines 4–6 of 10. Use offset=7 to read more.]"
	if res.Content.Text() != want {
		t.Errorf("got %q", res.Content.Text())
	}
	if d := details[ReadDetails](t, res); d.StartLine != 4 || d.EndLine != 6 || !d.Truncated {
		t.Errorf("details %+v", d)
	}
	tail := te.call(Read(), readArgs("f.txt", `,"offset":9`))
	if tail.Content.Text() != "     9\tl9\n    10\tl10" {
		t.Errorf("tail %q", tail.Content.Text())
	}
	past := te.call(Read(), readArgs("f.txt", `,"offset":11`))
	if !past.IsError || !strings.Contains(past.Content.Text(), "past the end") || !strings.Contains(past.Content.Text(), "10 lines") {
		t.Errorf("past EOF: %+v", past)
	}
	for _, bad := range []string{`,"offset":0`, `,"limit":0`, `,"offset":"2"`} {
		if r := te.call(Read(), readArgs("f.txt", bad)); !r.IsError {
			t.Errorf("args %s accepted", bad)
		}
	}
}

func TestReadDefaultLineLimit(t *testing.T) {
	te := newEnv(t)
	te.write("big.txt", strings.Repeat("x\n", 2500))
	res := te.call(Read(), readArgs("big.txt", ""))
	text := res.Content.Text()
	if !strings.Contains(text, "  2000\tx") || strings.Contains(text, "  2001\t") ||
		!strings.HasSuffix(text, "[Showing lines 1–2000 of 2500. Use offset=2001 to read more.]") {
		t.Errorf("tail of output: %q", text[len(text)-120:])
	}
}

func TestReadByteLimit(t *testing.T) {
	te := newEnv(t)
	line := strings.Repeat("y", 1000)
	te.write("wide.txt", strings.Repeat(line+"\n", 200)) // 200 KB
	res := te.call(Read(), readArgs("wide.txt", ""))
	if len(res.Content.Text()) > 52*1024 {
		t.Errorf("output is %d bytes; limit is 50 KB plus the note", len(res.Content.Text()))
	}
	d := details[ReadDetails](t, res)
	if !d.Truncated || d.EndLine >= 200 || !strings.Contains(res.Content.Text(), fmt.Sprintf("Use offset=%d", d.EndLine+1)) {
		t.Errorf("details %+v", d)
	}
}

func TestReadLongLineIsCut(t *testing.T) {
	te := newEnv(t)
	te.write("min.js", strings.Repeat("é", 5000)+"\nnext\n")
	res := te.call(Read(), readArgs("min.js", ""))
	lines := strings.Split(res.Content.Text(), "\n")
	if !strings.HasSuffix(lines[0], "… [line truncated]") || strings.Count(lines[0], "é") != 2000 || lines[1] != "     2\tnext" {
		t.Errorf("first line len %d, second %q", len(lines[0]), lines[1])
	}
	if !details[ReadDetails](t, res).Truncated {
		t.Error("cut line not flagged as truncated")
	}
}

func TestReadEncodingEdgeCases(t *testing.T) {
	te := newEnv(t)
	te.write("bom.txt", "\ufeffhello\nworld")
	te.write("crlf.txt", "one\r\ntwo\r\n")
	te.write("empty.txt", "")
	te.write("nonl.txt", "no newline at end")
	te.write("uni.txt", "日本語 🚀 é\n")
	te.write("latin1.txt", "caf\xe9\n")
	cases := map[string]string{
		"bom.txt":    "     1\thello\n     2\tworld",
		"crlf.txt":   "     1\tone\n     2\ttwo",
		"empty.txt":  "(empty.txt is empty)",
		"nonl.txt":   "     1\tno newline at end",
		"uni.txt":    "     1\t日本語 🚀 é",
		"latin1.txt": "     1\tcaf\ufffd",
	}
	for name, want := range cases {
		res := te.call(Read(), readArgs(name, ""))
		if res.IsError || res.Content.Text() != want {
			t.Errorf("%s: %q (err %v), want %q", name, res.Content.Text(), res.IsError, want)
		}
	}
	if d := details[ReadDetails](t, te.call(Read(), readArgs("empty.txt", ""))); d.TotalLines != 0 || d.StartLine != 0 {
		t.Errorf("empty details %+v", d)
	}
}

func TestReadRefusals(t *testing.T) {
	te := newEnv(t)
	te.write("bin.dat", "ELF\x00\x01\x02 binary")
	te.write("sub/x.txt", "x")
	cases := map[string]string{
		readArgs("bin.dat", ""):    "binary file",
		readArgs("missing.go", ""): "File not found: missing.go",
		readArgs("sub", ""):        "is a directory. Use ls",
		readArgs("", ""):           "invalid path",
		readArgs("a\x00b", ""):     "invalid path",
	}
	for args, want := range cases {
		res := te.call(Read(), args)
		if !res.IsError || !strings.Contains(res.Content.Text(), want) {
			t.Errorf("%s: %q, want error containing %q", args, res.Content.Text(), want)
		}
	}
}

func TestReadOutsideCWDIsAllowed(t *testing.T) {
	te := newEnv(t)
	other := newEnv(t)
	p := other.write("secret.txt", "visible")
	res := te.call(Read(), readArgs(p, ""))
	if res.IsError || !strings.Contains(res.Content.Text(), "visible") {
		t.Errorf("outside read: %+v", res)
	}
	if d := details[ReadDetails](t, res); !strings.HasPrefix(d.Path, "/") && !strings.Contains(d.Path, ":") {
		t.Errorf("outside path should be absolute in output, got %q", d.Path)
	}
}

func TestReadRecordsFileState(t *testing.T) {
	te := newEnv(t)
	p := te.write("long.txt", strings.Repeat("z\n", 5000))
	te.call(Read(), readArgs("long.txt", `,"limit":1`)) // partial read records the full-file hash
	status, _, err := te.tracker.Check(bg, te.tc.Env, p)
	if err != nil || status != contract.FileUnchanged {
		t.Errorf("status after partial read = %s %v", status, err)
	}
	te.write("long.txt", strings.Repeat("z\n", 4999)+"changed\n")
	if status, _, _ := te.tracker.Check(bg, te.tc.Env, p); status != contract.FileStale {
		t.Errorf("status after external change = %s", status)
	}
	te.tc.Files = nil // tracking disabled: read still works
	if res := te.call(Read(), readArgs("long.txt", `,"limit":1`)); res.IsError {
		t.Errorf("read without tracker: %+v", res)
	}
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadImages(t *testing.T) {
	te := newEnv(t)
	data := pngBytes(t, 3, 2)
	te.write("pic.dat", string(data)) // detected by content, not extension
	res := te.call(Read(), readArgs("pic.dat", ""))
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("image read: %+v", res)
	}
	if txt := res.Content[0].(*contract.TextBlock).Text; !strings.Contains(txt, "image/png") || !strings.Contains(txt, "3x2") {
		t.Errorf("description %q", txt)
	}
	img := res.Content[1].(*contract.ImageBlock)
	if img.MimeType != "image/png" || img.Data != base64.StdEncoding.EncodeToString(data) {
		t.Error("image data mismatch")
	}
	if d := details[ReadDetails](t, res); d.Image != "image/png" {
		t.Errorf("details %+v", d)
	}
	for name, content := range map[string]string{
		"a.jpg":  "\xff\xd8\xff\xe0 jpeg",
		"a.gif":  "GIF89a....",
		"a.webp": "RIFF\x00\x00\x00\x00WEBPVP8 ",
	} {
		te.write(name, content)
		if r := te.call(Read(), readArgs(name, "")); r.IsError || len(r.Content) != 2 {
			t.Errorf("%s: %+v", name, r)
		}
	}

	te.tc.Model.SupportsImages = false
	if r := te.call(Read(), readArgs("pic.dat", "")); !r.IsError || !strings.Contains(r.Content.Text(), "cannot read images") {
		t.Errorf("text-only model: %+v", r)
	}
	te.tc.Model.SupportsImages = true
	te.write("huge.png", "\x89PNG\r\n\x1a\n"+strings.Repeat("\x00", readMaxImage))
	if r := te.call(Read(), readArgs("huge.png", "")); !r.IsError || !strings.Contains(r.Content.Text(), "over") {
		t.Errorf("huge image: %+v", r)
	}
}

func TestReadNoEnv(t *testing.T) {
	te := newEnv(t)
	te.tc.Env = nil
	if r := te.call(Read(), readArgs("x", "")); !r.IsError || !strings.Contains(r.Content.Text(), "no execution environment") {
		t.Errorf("%+v", r)
	}
}

// flakyEnv wraps an ExecEnv so reads fail partway through.
type flakyEnv struct{ contract.ExecEnv }

type failAfter struct{ n int }

func (f *failAfter) Read(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, fmt.Errorf("disk read error")
	}
	n := min(len(p), f.n)
	for i := range n {
		p[i] = 'a'
	}
	f.n -= n
	return n, nil
}

func (f *failAfter) Close() error { return nil }

func (flakyEnv) OpenFile(context.Context, string) (io.ReadCloser, error) {
	return &failAfter{n: 100_000}, nil
}

func TestReadIOErrorFailsCleanly(t *testing.T) {
	te := newEnv(t)
	te.write("f.txt", "content")
	te.tc.Env = flakyEnv{te.tc.Env}
	res := te.call(Read(), readArgs("f.txt", ""))
	if !res.IsError || !strings.Contains(res.Content.Text(), "disk read error") {
		t.Errorf("%+v", res)
	}
	if status, _, _ := te.tracker.Check(bg, te.tc.Env, te.path("f.txt")); status != contract.FileNeverRead {
		t.Errorf("a failed read must not be recorded, status %s", status)
	}
}

func TestReadConcurrencyAndToolLists(t *testing.T) {
	if c := Read().Concurrency(json.RawMessage(`{"path":"a"}`), nil); c.Mode != contract.ConcurrencyShared {
		t.Errorf("read concurrency %+v", c)
	}
	names := func(ts []contract.Tool) string {
		var n []string
		for _, x := range ts {
			n = append(n, x.Spec().Name)
		}
		return strings.Join(n, ",")
	}
	if names(All(Options{})) == "" || names(ReadOnly()) == "" {
		t.Error("empty tool lists")
	}
	for _, x := range All(Options{}) {
		if err := tool.CheckTool(x); err != nil {
			t.Errorf("%s: %v", x.Spec().Name, err)
		}
	}
}

func TestDisplayPath(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "repo")
	cases := map[string]string{
		root:                               ".",
		filepath.Join(root, "src", "a.go"): "src/a.go",
		filepath.Join(string(filepath.Separator), "other", "b.go"):   filepath.ToSlash(filepath.Join(string(filepath.Separator), "other", "b.go")),
		filepath.Join(string(filepath.Separator), "repository", "x"): filepath.ToSlash(filepath.Join(string(filepath.Separator), "repository", "x")),
	}
	for in, want := range cases {
		if got := displayPath(root, in); got != want {
			t.Errorf("displayPath(%q) = %q, want %q", in, got, want)
		}
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if got := displayPath(root, filepath.Join(string(filepath.Separator), "REPO", "x")); got != "x" {
			t.Errorf("case-insensitive inside = %q", got)
		}
		if got := displayPath(root, filepath.Join(string(filepath.Separator), "Repo")); got != "." {
			t.Errorf("case-insensitive root = %q", got)
		}
	}
}
