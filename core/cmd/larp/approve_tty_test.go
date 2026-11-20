package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// termOut collects what the terminal shows.
type termOut struct {
	mu       sync.Mutex
	buf      strings.Builder
	consumed int
}

func (o *termOut) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *termOut) Close() error { return nil }

// fakeTerminal is a terminal: the test types into typed and reads what was shown from out.
type fakeTerminal struct {
	typed *io.PipeWriter
	out   *termOut
	ap    *ttyApprover
}

func newFakeTerminal(t *testing.T) *fakeTerminal {
	t.Helper()
	inR, inW := io.Pipe()
	ft := &fakeTerminal{typed: inW, out: &termOut{}}
	ft.ap = newTTYApproverOn(inR, ft.out)
	t.Cleanup(func() { ft.ap.Close(); _ = inW.Close() })
	return ft
}

// readPrompt returns what the terminal showed since the last call, once it ends in a question.
func (ft *fakeTerminal) readPrompt(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ft.out.mu.Lock()
		all := ft.out.buf.String()
		fresh := all[ft.out.consumed:]
		if strings.HasSuffix(fresh, ": ") {
			ft.out.consumed = len(all)
			ft.out.mu.Unlock()
			return fresh
		}
		ft.out.mu.Unlock()
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the terminal showed no question")
	return ""
}

func (ft *fakeTerminal) type_(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(ft.typed, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

type answer struct {
	resp contract.ApprovalResponse
	err  error
}

func ask(ap contract.Approver, ctx context.Context, req contract.ApprovalRequest) <-chan answer {
	ch := make(chan answer, 1)
	go func() {
		r, err := ap.Approve(ctx, req)
		ch <- answer{r, err}
	}()
	return ch
}

func wait(t *testing.T, ch <-chan answer) answer {
	t.Helper()
	select {
	case a := <-ch:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
		return answer{}
	}
}

func TestApproveTTYAnswers(t *testing.T) {
	verifyNoLeaks(t)
	req := contract.ApprovalRequest{
		ToolName: "bash", Args: []byte(`{"command":"rm -rf build"}`), Title: "Run a shell command?", Message: "deletes a directory",
		Tier: "high", Rule: "Bash(rm -rf build)",
	}
	for _, c := range []struct {
		typed string
		want  contract.ApprovalResponse
	}{
		{"y", contract.ApprovalResponse{Choice: contract.AllowOnce}},
		{"YES", contract.ApprovalResponse{Choice: contract.AllowOnce}},
		{"a", contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: "Bash(rm -rf build)"}},
		{"n", contract.ApprovalResponse{Choice: contract.Deny}},
		{"", contract.ApprovalResponse{Choice: contract.Deny}},
		{"n use the staging copy", contract.ApprovalResponse{Choice: contract.Deny, Message: "use the staging copy"}},
	} {
		ft := newFakeTerminal(t)
		ch := ask(ft.ap, context.Background(), req)
		prompt := ft.readPrompt(t)
		for _, want := range []string{"Run a shell command? [high risk]", "deletes a directory", `bash {"command":"rm -rf build"}`, "always allow (Bash(rm -rf build))"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("prompt lacks %q:\n%s", want, prompt)
			}
		}
		ft.type_(t, c.typed)
		if a := wait(t, ch); a.err != nil || a.resp != c.want {
			t.Errorf("typed %q: %+v, want %+v", c.typed, a, c.want)
		}
	}
}

func TestApproveTTYAlwaysOnlyWhenOffered(t *testing.T) {
	verifyNoLeaks(t)
	ft := newFakeTerminal(t)
	ch := ask(ft.ap, context.Background(), contract.ApprovalRequest{ToolName: "bash"}) // no rule
	if p := ft.readPrompt(t); strings.Contains(p, "always") || !strings.Contains(p, "Allow bash?") {
		t.Errorf("prompt %q", p)
	}
	ft.type_(t, "a") // not offered: asks again
	if p := ft.readPrompt(t); !strings.Contains(p, "answer y, a or n") {
		t.Errorf("no re-ask: %q", p)
	}
	ft.type_(t, "y")
	if a := wait(t, ch); a.err != nil || a.resp.Choice != contract.AllowOnce {
		t.Errorf("answer %+v", a)
	}
}

func TestApproveTTYDoesNotTakeStaleInputAndStopsOnCancel(t *testing.T) {
	verifyNoLeaks(t)
	ft := newFakeTerminal(t)
	ctx, cancel := context.WithCancel(context.Background())
	ch := ask(ft.ap, ctx, contract.ApprovalRequest{ToolName: "bash"})
	ft.readPrompt(t)
	cancel()
	if a := wait(t, ch); !errors.Is(a.err, context.Canceled) {
		t.Fatalf("answer %+v", a)
	}
	// A "y" typed after the first question ended must not answer the next one.
	ft.type_(t, "y")
	time.Sleep(20 * time.Millisecond)
	ch = ask(ft.ap, context.Background(), contract.ApprovalRequest{ToolName: "bash"})
	ft.readPrompt(t)
	ft.type_(t, "n")
	if a := wait(t, ch); a.err != nil || a.resp.Choice != contract.Deny {
		t.Errorf("the stale answer was used: %+v", a)
	}
}

func TestApproveTTYClosedTerminalIsAnError(t *testing.T) {
	verifyNoLeaks(t)
	ft := newFakeTerminal(t)
	ch := ask(ft.ap, context.Background(), contract.ApprovalRequest{ToolName: "bash"})
	ft.readPrompt(t)
	_ = ft.typed.Close()
	if a := wait(t, ch); a.err == nil || !strings.Contains(a.err.Error(), "terminal was closed") {
		t.Errorf("answer %+v", a)
	}
}

func TestApproveTTYFlag(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	r := larp(t, home, "", "--approve-tty", "--mock", hello, "-C", cwd, "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "--approve-tty is for print mode") {
		t.Errorf("without -p: %+v", r)
	}

	// With no terminal the flag is an error, and the run never starts.
	old := openTTY
	defer func() { openTTY = old }()
	openTTY = func() (io.ReadCloser, io.WriteCloser, error) { return nil, nil, errors.New("no such device") }
	r = larp(t, home, "", "-p", "--approve-tty", "--mock", hello, "-C", cwd, "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "--approve-tty needs a controlling terminal") || !strings.Contains(r.err.Error(), "no such device") || r.out != "" {
		t.Errorf("no terminal: %+v", r)
	}

	// With a terminal the run goes on.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() { _, _ = io.Copy(io.Discard, outR) }()
	openTTY = func() (io.ReadCloser, io.WriteCloser, error) { return inR, outW, nil }
	r = larp(t, home, "", "-p", "--approve-tty", "--mock", hello, "-C", cwd, "hi")
	if r.err != nil || r.out != "The workspace is ready.\n" {
		t.Errorf("with a terminal: %+v", r)
	}
	_ = inW.Close()
	_ = outR.Close()
}
