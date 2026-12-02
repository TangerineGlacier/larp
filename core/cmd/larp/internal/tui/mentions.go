package tui

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/TangerineGlacier/larp/core/internal/ignore"
)

// @path mentions (ISSUES.md #4): typing "@" in the prompt opens a menu of files and directories under
// the working directory (what .gitignore and .ignore leave), and a path mentioned in a message is
// attached to it: a file's contents, a directory's listing. You may mention a path outside the working
// directory (@../PLAN.md, @~/notes/x.md): you named it. Credentials are never attached (Runtime.MayAttach).

const (
	mentionMenuRows   = 50        // completions offered
	mentionWalkLimit  = 4000      // directory entries looked at when searching by name
	mentionWalkDepth  = 5         // how deep a search by name goes
	mentionFileLimit  = 100 << 10 // bytes of one file attached
	mentionTotalLimit = 400 << 10 // bytes of all files attached to one message
	mentionDirLimit   = 300       // entries of one directory listing
	mentionBinaryScan = 8000      // bytes looked at for a NUL, to tell a binary file
)

// mentionStart is the index of the "@" that starts the last word of v when that word is a mention being
// typed, else -1.
func mentionStart(v string) int {
	i := strings.LastIndexAny(v, " \t\n") + 1
	if i < len(v) && v[i] == '@' {
		return i
	}
	return -1
}

// ignoreStack is the ignore files that apply inside dir, from the working directory down: .gitignore and
// .ignore of each directory on the way.
func ignoreStack(root, dir string) *ignore.Stack {
	stack := &ignore.Stack{}
	rels := []string{""}
	if rel := mentionRel(root, dir); rel != "" {
		cur := ""
		for _, part := range strings.Split(rel, "/") {
			cur = path.Join(cur, part)
			rels = append(rels, cur)
		}
	}
	for _, rel := range rels {
		for _, name := range []string{".gitignore", ".ignore"} {
			if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel), name)); err == nil {
				stack = stack.Push(ignore.Parse(rel, b))
			}
		}
	}
	return stack
}

// skipEntry says whether a directory entry is left out of mention completion: .git, hidden entries
// unless the person typed a dot, and what the ignore files ignore.
func skipEntry(stack *ignore.Stack, rel, name string, isDir, wantHidden bool) bool {
	if name == ".git" || (!wantHidden && strings.HasPrefix(name, ".")) {
		return true
	}
	return stack.Ignored(rel, isDir)
}

// mentionCompletions are the menu entries for the text typed after "@": the entries of a directory when
// it names one ("core/ap"), else the files and directories under the working directory whose name
// contains it.
func (m *tuiModel) mentionCompletions(query string) []completion {
	root := m.cwd()
	if strings.Contains(query, "/") || query == "" {
		return m.listMention(root, query)
	}
	return m.searchMention(root, query)
}

// listMention lists the entries of the directory part of query that start with its last part.
func (m *tuiModel) listMention(root, query string) []completion {
	dirPart, base := "", query
	if i := strings.LastIndex(query, "/"); i >= 0 {
		dirPart, base = query[:i+1], query[i+1:]
	}
	dir := m.mentionPath(dirPart)
	if dir == "" {
		return nil
	}
	if ok, _, _ := m.rt.MayAttach(dir); !ok {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	if mentionRel(root, dir) == "" && dir != root {
		root = dir // outside the working directory: its own ignore files apply
	}
	stack := ignoreStack(root, dir)
	relDir := mentionRel(root, dir)
	var dirs, files []completion
	for _, e := range entries {
		name := e.Name()
		isDir := e.IsDir()
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) ||
			skipEntry(stack, path.Join(relDir, name), name, isDir, strings.HasPrefix(base, ".")) ||
			!m.mayAttach(filepath.Join(dir, name)) {
			continue
		}
		c := completion{mention: true, text: dirPart + name}
		if isDir {
			c.text += "/"
			c.help = "directory"
			dirs = append(dirs, c)
			continue
		}
		if info, err := e.Info(); err == nil {
			c.help = humanBytes(int(info.Size()))
		}
		files = append(files, c)
	}
	return capMentions(append(dirs, files...))
}

// searchMention finds files and directories below root whose name contains q, shallowest first.
func (m *tuiModel) searchMention(root, q string) []completion {
	q = strings.ToLower(q)
	type hit struct {
		c      completion
		depth  int
		prefix bool
	}
	var hits []hit
	seen := 0
	var walk func(dir, rel string, depth int, stack *ignore.Stack)
	walk = func(dir, rel string, depth int, stack *ignore.Stack) {
		if depth > mentionWalkDepth || seen > mentionWalkLimit {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, name := range []string{".gitignore", ".ignore"} {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && rel != "" {
				stack = stack.Push(ignore.Parse(rel, b))
			}
		}
		for _, e := range entries {
			if seen++; seen > mentionWalkLimit {
				return
			}
			name, isDir := e.Name(), e.IsDir()
			r := path.Join(rel, name)
			if skipEntry(stack, r, name, isDir, strings.HasPrefix(q, ".")) {
				continue
			}
			if lower := strings.ToLower(name); strings.Contains(lower, q) && m.mayAttach(filepath.Join(dir, name)) {
				c := completion{mention: true, text: r}
				if isDir {
					c.text += "/"
					c.help = "directory"
				} else if info, err := e.Info(); err == nil {
					c.help = humanBytes(int(info.Size()))
				}
				hits = append(hits, hit{c, depth, strings.HasPrefix(lower, q)})
			}
			if isDir {
				walk(filepath.Join(dir, name), r, depth+1, stack)
			}
		}
	}
	walk(root, "", 0, ignoreStack(root, root))
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.prefix != b.prefix {
			return a.prefix
		}
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		return a.c.text < b.c.text
	})
	out := make([]completion, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.c)
	}
	return capMentions(out)
}

// mayAttach is Runtime.MayAttach without the reason: what cannot be attached is not offered.
func (m *tuiModel) mayAttach(abs string) bool {
	ok, _, _ := m.rt.MayAttach(abs)
	return ok
}

func capMentions(cs []completion) []completion {
	if len(cs) > mentionMenuRows {
		cs = cs[:mentionMenuRows]
	}
	return cs
}

// mentionPath is the absolute path a mention names: relative to the working directory, or starting
// with ~/ or /. "" when it cannot be made one.
func (m *tuiModel) mentionPath(p string) string {
	switch {
	case p == "":
		return m.cwd()
	case p == "~" || strings.HasPrefix(p, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return filepath.Join(home, p[1:])
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	}
	return filepath.Join(m.cwd(), filepath.FromSlash(p))
}

// mentionRel is dir relative to root in slash form, "" for root itself or what is not below it.
func mentionRel(root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// mentionRe finds the words of a message that start with "@" (at its start or after a space).
var mentionRe = regexp.MustCompile(`(?:^|\s)@([^\s@]+)`)

// attachMentions returns text with what it @mentions appended: a file's contents (up to 100 KB, one
// that is binary or too much for the message is left out) or a directory's listing. A word that does not
// name an existing path (@google, an e-mail's @) is left alone; one that does but may not be read says
// why. What was attached, and what was not, is said in the transcript.
func (m *tuiModel) attachMentions(text string) string {
	matches := mentionRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return text
	}
	var sb strings.Builder
	sb.WriteString(text)
	done := map[string]bool{}
	total := 0
	for _, match := range matches {
		raw := strings.TrimRight(match[1], ".,;:!?)]}'\"")
		abs := m.mentionPath(raw)
		if abs == "" || done[abs] {
			continue
		}
		fi, err := os.Stat(abs)
		if err != nil {
			continue
		}
		done[abs] = true
		shown := "@" + raw
		ok, outside, why := m.rt.MayAttach(abs)
		if !ok {
			m.appendInfo("Not attached " + shown + ": " + why + ".")
			continue
		}
		where := ""
		if outside {
			where = ", outside the working directory"
		}
		if fi.IsDir() {
			listing, n := m.dirListing(abs)
			fmt.Fprintf(&sb, "\n\n<attached path=%q kind=\"directory\">\n%s</attached>", raw, listing)
			m.appendInfo(fmt.Sprintf("Attached %s (%s%s).", shown, entries(n), where))
			continue
		}
		data, note := readForMention(abs, fi.Size(), mentionTotalLimit-total)
		if note != "" && data == nil {
			m.appendInfo("Not attached " + shown + ": " + note + ".")
			continue
		}
		total += len(data)
		fmt.Fprintf(&sb, "\n\n<attached path=%q>\n%s", raw, data)
		if !bytes.HasSuffix(data, []byte("\n")) {
			sb.WriteString("\n")
		}
		sb.WriteString("</attached>")
		msg := fmt.Sprintf("Attached %s (%s%s)", shown, humanBytes(len(data)), where)
		if note != "" {
			msg += ", " + note
		}
		m.appendInfo(msg + ".")
	}
	m.refresh()
	return sb.String()
}

// readForMention reads a file for a mention, cut to the room left. It returns no data and a reason when
// the file is binary or no room is left.
func readForMention(abs string, size int64, room int) ([]byte, string) {
	if room <= 0 {
		return nil, "too much is attached to this message already"
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err.Error()
	}
	defer f.Close()
	limit := min(mentionFileLimit, room)
	buf := make([]byte, limit+1)
	n, _ := f.Read(buf)
	for n < len(buf) { // Read may return less than asked
		k, err := f.Read(buf[n:])
		n += k
		if err != nil || k == 0 {
			break
		}
	}
	buf = buf[:n]
	if bytes.IndexByte(buf[:min(len(buf), mentionBinaryScan)], 0) >= 0 {
		return nil, "it is a binary file"
	}
	if len(buf) > limit {
		return buf[:limit], fmt.Sprintf("cut at %s of %s", humanBytes(limit), humanBytes(int(size)))
	}
	return buf, ""
}

// dirListing lists a directory's entries (dirs with a trailing slash), without what the ignore files
// ignore, and how many it lists.
func (m *tuiModel) dirListing(dir string) (string, int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "(cannot read: " + err.Error() + ")\n", 0
	}
	root := m.cwd()
	stack := ignoreStack(root, dir)
	relDir := mentionRel(root, dir)
	var sb strings.Builder
	n := 0
	for _, e := range entries {
		name := e.Name()
		if name == ".git" || stack.Ignored(path.Join(relDir, name), e.IsDir()) {
			continue
		}
		if n++; n > mentionDirLimit {
			sb.WriteString("… (more entries not listed)\n")
			n = mentionDirLimit
			break
		}
		sb.WriteString(name)
		if e.IsDir() {
			sb.WriteString("/")
		}
		sb.WriteString("\n")
	}
	return sb.String(), n
}

func entries(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}
