package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/execenv/docker"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
)

func TestMain(m *testing.M) {
	// Tests never download ripgrep or fd (D-059); the ones that exercise the downloader use their own server.
	_ = os.Setenv("LARP_NO_DOWNLOAD", "1")
	larptest.VerifyNoLeaks(m)
}

var bg = context.Background()

// testEnv is a temp working directory with a tool context, like the agent builds.
type testEnv struct {
	t       *testing.T
	dir     string
	tc      *contract.ToolContext
	tracker *execenv.Tracker
	updates []contract.ToolUpdate
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var env contract.ExecEnv
	if c := os.Getenv("LARP_TEST_DOCKER"); c != "" {
		// The same suite against a container (CORE-053). The container must see the host
		// temp directory at the same path, e.g. docker run -v /tmp:/tmp.
		env, err = docker.New(context.Background(), c, dir)
	} else {
		env, err = execenv.NewLocal(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	te := &testEnv{t: t, dir: dir, tracker: execenv.NewTracker()}
	te.tc = &contract.ToolContext{
		CWD: dir, Env: env, Files: te.tracker, Model: larptest.DefaultModel, ToolCallID: "call_test",
		Update: func(u contract.ToolUpdate) { te.updates = append(te.updates, u) },
	}
	return te
}

func (te *testEnv) path(rel string) string { return filepath.Join(te.dir, filepath.FromSlash(rel)) }

func (te *testEnv) write(rel string, content string) string {
	te.t.Helper()
	p := te.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		te.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		te.t.Fatal(err)
	}
	return p
}

func (te *testEnv) readFile(rel string) string {
	te.t.Helper()
	b, err := os.ReadFile(te.path(rel))
	if err != nil {
		te.t.Fatal(err)
	}
	return string(b)
}

// call validates args against the tool's schema (as the agent does) and executes it.
func (te *testEnv) call(t contract.Tool, args string) contract.ToolResult {
	te.t.Helper()
	if err := tool.ValidateArgs(t.Spec(), json.RawMessage(args)); err != nil {
		return tool.Fail(err.Error())
	}
	res, err := t.Execute(bg, json.RawMessage(args), te.tc)
	if err != nil {
		return tool.Fail("Error: " + err.Error())
	}
	return res
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func details[T any](t *testing.T, res contract.ToolResult) T {
	t.Helper()
	var d T
	if err := json.Unmarshal(res.Details, &d); err != nil {
		t.Fatalf("details %s: %v", res.Details, err)
	}
	return d
}
