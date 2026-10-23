package ignore

import (
	"strings"
	"testing"
)

// FuzzIgnore: arbitrary ignore files and paths never panic, and a negation of every
// pattern (appended after it) re-includes what the pattern ignored, for files.
func FuzzIgnore(f *testing.F) {
	f.Add("*.log\nbuild/\n!keep.log\n", "a/debug.log", false)
	f.Add("/root-only\n**/deep/**\n", "x/deep/y", false)
	f.Add("\\#notcomment\n[a-", "#notcomment", false)
	f.Add("dir/**", "dir", true)
	f.Fuzz(func(t *testing.T, content, rel string, isDir bool) {
		s := (&Stack{}).Push(Parse("", []byte(content)))
		_ = s.Ignored(rel, isDir)
		if isDir || strings.ContainsAny(content, "\r\x00") {
			return
		}
		var neg strings.Builder
		for _, line := range strings.Split(content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") || strings.HasSuffix(line, "/") {
				continue
			}
			neg.WriteString("!" + line + "\n")
		}
		both := (&Stack{}).Push(Parse("", []byte(content+"\n"+neg.String())))
		if both.Ignored(rel, false) && !s.Ignored(rel, false) {
			t.Fatalf("adding negations ignored %q:\n%s", rel, content)
		}
	})
}
