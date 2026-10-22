// Package ignore implements .gitignore pattern matching (also used for .ignore files),
// following git's rules: last matching pattern wins, deeper files override shallower
// ones, "!" re-includes, a trailing "/" matches directories only, and a pattern with a
// slash at the start or middle is relative to its file's directory while one without
// matches at any depth.
package ignore

import (
	"bufio"
	"bytes"
	"path"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type rule struct {
	pattern string // doublestar pattern relative to the file's directory
	negate  bool
	dirOnly bool
}

// File is the parsed content of one ignore file.
type File struct {
	base  string // directory of the file, slash-separated and relative to the walk root ("" = root)
	rules []rule
}

// Parse parses an ignore file located in base (relative to the walk root, "" for root).
func Parse(base string, content []byte) *File {
	f := &File{base: strings.Trim(base, "/")}
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for sc.Scan() {
		if r, ok := parseLine(sc.Text()); ok {
			f.rules = append(f.rules, r)
		}
	}
	return f
}

func parseLine(line string) (rule, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}
	line = trimTrailingSpaces(line)
	var r rule
	switch {
	case strings.HasPrefix(line, `\#`), strings.HasPrefix(line, `\!`):
		line = line[1:]
	case strings.HasPrefix(line, "!"):
		r.negate = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return rule{}, false
	}
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	// gitignore has no brace alternation; doublestar does.
	line = strings.NewReplacer("{", `\{`, "}", `\}`).Replace(line)
	if !anchored {
		line = "**/" + line
	}
	if strings.HasSuffix(line, "/**") {
		// "dir/**" matches everything inside dir but not dir itself; doublestar's "/**"
		// also matches zero levels.
		line += "/*"
	}
	r.pattern = line
	return r, true
}

// trimTrailingSpaces removes unescaped trailing spaces.
func trimTrailingSpaces(s string) string {
	for strings.HasSuffix(s, " ") && !strings.HasSuffix(s, `\ `) {
		s = s[:len(s)-1]
	}
	if strings.HasSuffix(s, `\ `) {
		s = s[:len(s)-2] + " "
	}
	return s
}

// match reports whether the file has an opinion on rel (relative to the walk root) and
// whether that opinion is "ignored".
func (f *File) match(rel string, isDir bool) (decided, ignored bool) {
	sub := rel
	if f.base != "" {
		if !strings.HasPrefix(rel, f.base+"/") {
			return false, false
		}
		sub = rel[len(f.base)+1:]
	}
	for i := len(f.rules) - 1; i >= 0; i-- {
		r := f.rules[i]
		if r.dirOnly && !isDir {
			continue
		}
		if ok, _ := doublestar.Match(r.pattern, sub); ok {
			return true, !r.negate
		}
	}
	return false, false
}

// Stack is the ignore files that apply to a walk, from the root down.
type Stack struct{ files []*File }

// Push adds a file; files pushed later (deeper directories) take precedence.
func (s *Stack) Push(f *File) *Stack {
	return &Stack{files: append(append([]*File(nil), s.files...), f)}
}

// Ignored reports whether rel (slash-separated, relative to the walk root) is ignored by
// the files in the stack. It does not consider parent directories: a walker that skips
// ignored directories gets git's rule that nothing inside an ignored directory can be
// re-included.
func (s *Stack) Ignored(rel string, isDir bool) bool {
	rel = path.Clean(strings.TrimPrefix(rel, "/"))
	for i := len(s.files) - 1; i >= 0; i-- {
		if decided, ignored := s.files[i].match(rel, isDir); decided {
			return ignored
		}
	}
	return false
}
