// Package routeeval is the routing eval (CORE-108): it runs a set of small repository tasks
// through the RPC protocol under several model setups (frontier only, mid only, mid with
// escalation, the full router) and reports pass rate, cost, tokens and turns for each.
//
// The same harness runs the context eval (CORE-112): long tasks, sessions of several prompts
// with hidden acceptance tests, under setups with eviction and decision compaction on or off,
// reported by WriteContextReport (context size per call, cache hit ratio, compactions,
// evictions, cost and pass rate).
//
// A task is a directory holding the files the agent starts from, the tests that decide whether
// it passed, and task.json. The harness copies the files to a fresh workspace, sends the prompt
// over RPC, restores the protected files (the tests, so editing them cannot pass a task) and runs
// the check command. The server is given as a function (Serve) so the package does not import
// the binary: the eval test in cmd/larp-rpc passes larp-rpc's own command.
package routeeval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// TaskFile is the task description inside a task directory.
const TaskFile = "task.json"

// Task is one repository task.
type Task struct {
	// Name is the task directory's name.
	Name string `json:"-"`
	// Dir is the task directory.
	Dir string `json:"-"`
	// Prompt is the user message. A task has Prompt or Prompts, not both.
	Prompt string `json:"prompt,omitempty"`
	// Prompts are user messages sent one after another in the same session, each once the run of
	// the one before has ended: a long session (the context eval, CORE-112). The check runs after
	// the last.
	Prompts []string `json:"prompts,omitempty"`
	// Check is the command that decides the task, run in the workspace: exit status 0 passes.
	Check []string `json:"check"`
	// Protect lists files (relative, slash-separated) restored from Dir before the check, so an
	// agent that edits the tests cannot pass.
	Protect []string `json:"protect"`
	// Hidden lists files (relative, slash-separated) kept out of the workspace and copied in
	// before the check, like Protect: acceptance tests for the later prompts of a long session,
	// which the agent must not see before it is asked.
	Hidden []string `json:"hidden,omitempty"`
	// Difficulty is a label for the report (easy, medium, hard); the router never sees it.
	Difficulty string `json:"difficulty,omitempty"`
}

// LoadTasks reads every subdirectory of dir that holds a task.json, sorted by name.
func LoadTasks(dir string) ([]Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("routeeval: %w", err)
	}
	var tasks []Task
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name(), TaskFile)
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("routeeval: %w", err)
		}
		t := Task{Name: e.Name(), Dir: filepath.Join(dir, e.Name())}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&t); err != nil {
			return nil, fmt.Errorf("routeeval: %s: %w", path, err)
		}
		if (t.Prompt == "") == (len(t.Prompts) == 0) || len(t.Check) == 0 {
			return nil, fmt.Errorf("routeeval: %s: a task needs a check and either a prompt or prompts", path)
		}
		for _, p := range t.AllPrompts() {
			if strings.TrimSpace(p) == "" {
				return nil, fmt.Errorf("routeeval: %s: an empty prompt", path)
			}
		}
		for _, p := range append(append([]string(nil), t.Protect...), t.Hidden...) {
			if _, err := os.Stat(filepath.Join(t.Dir, filepath.FromSlash(p))); err != nil {
				return nil, fmt.Errorf("routeeval: %s: protected or hidden file: %w", path, err)
			}
		}
		tasks = append(tasks, t)
	}
	slices.SortFunc(tasks, func(a, b Task) int { return strings.Compare(a.Name, b.Name) })
	if len(tasks) == 0 {
		return nil, fmt.Errorf("routeeval: no tasks in %s", dir)
	}
	return tasks, nil
}

// AllPrompts returns the task's prompts in the order they are sent.
func (t Task) AllPrompts() []string {
	if len(t.Prompts) > 0 {
		return t.Prompts
	}
	return []string{t.Prompt}
}

// Workspace copies the task's files, except task.json and the hidden ones, to dst.
func (t Task) Workspace(dst string) error {
	return filepath.WalkDir(t.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(t.Dir, path)
		if err != nil {
			return err
		}
		if rel == TaskFile || slices.Contains(t.Hidden, filepath.ToSlash(rel)) {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// RunCheck restores the protected files in the workspace ws, adds the hidden ones, and runs the
// check there. It returns
// whether the check passed and its combined output; err is a check that could not be started.
func (t Task) RunCheck(ctx context.Context, ws string, env []string) (bool, string, error) {
	for _, p := range append(append([]string(nil), t.Protect...), t.Hidden...) {
		if err := copyFile(filepath.Join(t.Dir, filepath.FromSlash(p)), filepath.Join(ws, filepath.FromSlash(p))); err != nil {
			return false, "", fmt.Errorf("routeeval: restoring %s: %w", p, err)
		}
	}
	cmd := exec.CommandContext(ctx, t.Check[0], t.Check[1:]...) //nolint:gosec // the task set's own command
	cmd.Dir = ws
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, string(out), nil
	case errors.As(err, &exit):
		return false, string(out), nil
	}
	return false, string(out), fmt.Errorf("routeeval: check %v: %w", t.Check, err)
}
