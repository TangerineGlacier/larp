package session

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// DefaultHome returns the L.A.R.P. home directory: $LARP_HOME, else ~/.larp.
func DefaultHome() (string, error) {
	if h := os.Getenv("LARP_HOME"); h != "" {
		return h, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("session: cannot find the home directory (set LARP_HOME): %w", err)
	}
	return filepath.Join(home, ".larp"), nil
}

// JSONL stores sessions as append-only JSON-lines files under <home>/sessions/<cwd-slug>/.
// Each file starts with a SessionHeader line followed by one SessionEntry per line.
type JSONL struct {
	dir  string
	opts Options
}

var _ contract.SessionStore = (*JSONL)(nil)

// NewJSONL returns a store rooted at home (see DefaultHome).
func NewJSONL(home string, opts Options) *JSONL {
	return &JSONL{dir: filepath.Join(home, "sessions"), opts: opts.withDefaults()}
}

// Dir returns the directory holding the session folders.
func (j *JSONL) Dir() string { return j.dir }

// jsonlSession is a session backed by a file.
type jsonlSession struct {
	*sess
	path     string
	warnings []string
}

// Path returns the session file.
func (s *jsonlSession) Path() string { return s.path }

// Warnings returns problems found while reading a session file (e.g. a torn last line);
// nil for sessions that were not read from disk or read cleanly.
func Warnings(s contract.Session) []string {
	if js, ok := s.(*jsonlSession); ok {
		return append([]string(nil), js.warnings...)
	}
	return nil
}

// Path returns the file of a JSONL-backed session ("" for other sessions).
func Path(s contract.Session) string {
	if js, ok := s.(*jsonlSession); ok {
		return js.path
	}
	return ""
}

// Create implements contract.SessionStore.
func (j *JSONL) Create(ctx context.Context, o contract.CreateOptions) (contract.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h := newHeader(j.opts, o)
	return j.create(h, nil)
}

func (j *JSONL) create(h contract.SessionHeader, entries []contract.SessionEntry) (*jsonlSession, error) {
	dir := filepath.Join(j.dir, cwdSlug(h.CWD))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	stamp := j.opts.Clock().UTC().Format("20060102T150405Z")
	path := filepath.Join(dir, stamp+"_"+h.ID+".jsonl")
	var buf bytes.Buffer
	for _, v := range append([]any{h}, toAny(entries)...) {
		line, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("session: encode: %w", err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("session: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	s := &jsonlSession{path: path}
	s.sess = newSess(h, j.opts, j.appender(path))
	for _, e := range entries {
		s.load(e)
	}
	return s, nil
}

func toAny(entries []contract.SessionEntry) []any {
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = e
	}
	return out
}

// appender returns a persist function that appends one line to path with a single write.
func (j *JSONL) appender(path string) func([]byte) error {
	return func(line []byte) error {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		n, err := f.Write(line)
		if err == nil && n != len(line) {
			err = io.ErrShortWrite
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

// Open implements contract.SessionStore.
func (j *JSONL) Open(ctx context.Context, id string) (contract.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := j.find(id)
	if err != nil {
		return nil, err
	}
	return j.load(path)
}

// OpenFile opens a session from a file path.
func (j *JSONL) OpenFile(ctx context.Context, path string) (contract.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return j.load(path)
}

func (j *JSONL) find(id string) (string, error) {
	if id == "" || strings.ContainsAny(id, `/\*?[`) {
		return "", fmt.Errorf("session: invalid id %q", id)
	}
	matches, err := filepath.Glob(filepath.Join(j.dir, "*", "*_"+id+".jsonl"))
	if err != nil {
		return "", fmt.Errorf("session: %w", err)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("session %s %w", id, ErrNotFound)
	}
	return matches[0], nil
}

// load reads a session file. A torn final line (a crash mid-write) and unreadable lines
// are skipped and reported as warnings; the session stays usable.
func (j *JSONL) load(path string) (*jsonlSession, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("session file %s %w", path, ErrNotFound)
		}
		return nil, fmt.Errorf("session: %w", err)
	}
	lines := bytes.Split(data, []byte("\n"))
	torn := len(data) > 0 && data[len(data)-1] != '\n'
	var h contract.SessionHeader
	if err := json.Unmarshal(lines[0], &h); err != nil || h.Type != "session" {
		return nil, fmt.Errorf("session: %s does not start with a session header", path)
	}
	if h.Version > contract.SessionFormatVersion {
		return nil, fmt.Errorf("session: %s uses format version %d; this build reads up to %d", path, h.Version, contract.SessionFormatVersion)
	}
	s := &jsonlSession{path: path}
	s.sess = newSess(h, j.opts, j.appender(path))
	for i, line := range lines[1:] {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		e, err := contract.UnmarshalEntry(line)
		if err != nil {
			last := i == len(lines)-2
			if last && torn {
				s.warnings = append(s.warnings, fmt.Sprintf("skipped an incomplete last line (%d bytes), probably from an interrupted write", len(line)))
			} else {
				s.warnings = append(s.warnings, fmt.Sprintf("skipped unreadable line %d: %v", i+2, err))
			}
			continue
		}
		s.load(e)
	}
	if torn {
		// Make the next append start on a fresh line.
		if err := j.appender(path)([]byte("\n")); err != nil {
			return nil, fmt.Errorf("session: repair torn line: %w", err)
		}
	}
	return s, nil
}

// Fork implements contract.SessionStore.
func (j *JSONL) Fork(ctx context.Context, sessionID, entryID string) (contract.Session, error) {
	src, err := j.Open(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	path, err := forkPath(src, entryID)
	if err != nil {
		return nil, err
	}
	h := newHeader(j.opts, contract.CreateOptions{CWD: src.Header().CWD, ParentSessionID: sessionID, ForkedFromEntryID: entryID})
	return j.create(h, path)
}

// List implements contract.SessionStore. It reads each file once, decoding only the
// header, user messages, and metadata lines.
func (j *JSONL) List(ctx context.Context, f contract.ListFilter) ([]contract.SessionSummary, error) {
	dirs, err := os.ReadDir(j.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []contract.SessionSummary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	out := []contract.SessionSummary{}
	for _, d := range dirs {
		if !d.IsDir() || (f.CWD != "" && d.Name() != cwdSlug(f.CWD)) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(j.dir, d.Name()))
		if err != nil {
			continue
		}
		for _, fi := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if fi.IsDir() || !strings.HasSuffix(fi.Name(), ".jsonl") {
				continue
			}
			sum, ok := quickSummary(filepath.Join(j.dir, d.Name(), fi.Name()))
			if ok && (f.CWD == "" || sum.CWD == f.CWD) {
				out = append(out, sum)
			}
		}
	}
	sortSummaries(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

var (
	messagePrefix  = []byte(`{"type":"message"`)
	metadataPrefix = []byte(`{"type":"metadata"`)
	userRole       = []byte(`"role":"user"`)
)

func quickSummary(path string) (contract.SessionSummary, bool) {
	f, err := os.Open(path)
	if err != nil {
		return contract.SessionSummary{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<20)
	if !sc.Scan() {
		return contract.SessionSummary{}, false
	}
	var h contract.SessionHeader
	if json.Unmarshal(sc.Bytes(), &h) != nil || h.Type != "session" {
		return contract.SessionSummary{}, false
	}
	sum := contract.SessionSummary{ID: h.ID, Path: path, CWD: h.CWD, CreatedAt: h.CreatedAt, UpdatedAt: h.CreatedAt, ParentSessionID: h.ParentSessionID}
	for sc.Scan() {
		line := sc.Bytes()
		switch {
		case bytes.HasPrefix(line, messagePrefix):
			sum.MessageCount++
			if sum.FirstUserText == "" && bytes.Contains(line, userRole) {
				if e, err := contract.UnmarshalEntry(line); err == nil {
					if u, ok := e.(*contract.MessageEntry).Message.(*contract.UserMessage); ok {
						sum.FirstUserText = firstLineOf(u.Content.Text())
					}
				}
			}
		case bytes.HasPrefix(line, metadataPrefix):
			if e, err := contract.UnmarshalEntry(line); err == nil {
				if m := e.(*contract.MetadataEntry); m.Key == "name" {
					var name string
					if jsonString(m.Value, &name) {
						sum.Name = name
					}
				}
			}
		}
	}
	if st, err := f.Stat(); err == nil {
		sum.UpdatedAt = max(sum.UpdatedAt, st.ModTime().UnixMilli())
	}
	return sum, true
}

// cwdSlug turns a directory into a folder name: unsafe characters become "-", and long
// paths are shortened with a hash so names stay unique and portable.
func cwdSlug(cwd string) string {
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_':
			return r
		}
		return '-'
	}, cwd)
	if len(slug) <= 80 {
		return slug
	}
	sum := sha256.Sum256([]byte(cwd))
	return slug[len(slug)-60:] + "-" + hex.EncodeToString(sum[:4])
}

func firstLineOf(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(line); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return line
}

func jsonString(raw json.RawMessage, out *string) bool { return json.Unmarshal(raw, out) == nil }
