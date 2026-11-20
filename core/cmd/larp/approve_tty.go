package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/TangerineGlacier/larp/core/contract"
)

// openTTY opens the controlling terminal for reading and writing: /dev/tty, or CONIN$ and
// CONOUT$ on Windows. It is a variable so that tests can supply a pipe.
var openTTY = func() (io.ReadCloser, io.WriteCloser, error) {
	inName, outName := "/dev/tty", "/dev/tty"
	if runtime.GOOS == "windows" {
		inName, outName = "CONIN$", "CONOUT$"
	}
	in, err := os.OpenFile(inName, os.O_RDONLY, 0)
	if err != nil {
		return nil, nil, err
	}
	out, err := os.OpenFile(outName, os.O_WRONLY, 0)
	if err != nil {
		_ = in.Close()
		return nil, nil, err
	}
	return in, out, nil
}

// ttyApprover asks the user on the controlling terminal. Print mode reads a piped stdin as the
// message and writes the answer to stdout, so questions can use neither.
type ttyApprover struct {
	out   io.WriteCloser
	lines chan string
	close func()
	mu    sync.Mutex // one question at a time
}

// newTTYApprover opens the terminal and starts reading it. The caller closes the result. With no
// terminal it fails, so that --approve-tty cannot silently leave a run without a user to ask.
func newTTYApprover() (*ttyApprover, error) {
	in, out, err := openTTY()
	if err != nil {
		return nil, fmt.Errorf("--approve-tty needs a controlling terminal, and none could be opened (%w)", err)
	}
	return newTTYApproverOn(in, out), nil
}

// newTTYApproverOn reads answers from in and writes questions to out.
func newTTYApproverOn(in io.ReadCloser, out io.WriteCloser) *ttyApprover {
	t := &ttyApprover{out: out, lines: make(chan string)}
	done := make(chan struct{})
	t.close = func() { _ = in.Close(); _ = out.Close(); close(done) }
	go func() {
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			select {
			case t.lines <- sc.Text():
			case <-done:
				return
			}
		}
		close(t.lines)
	}()
	return t
}

// Close releases the terminal.
func (t *ttyApprover) Close() { t.close() }

var _ contract.Approver = (*ttyApprover)(nil)

// Approve implements contract.Approver. Answers: y or yes (allow once), a or always (allow
// always, when offered), and n, no or an empty line (deny); text after "n" is a note for the model.
func (t *ttyApprover) Approve(ctx context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// Anything typed while no question was open is not an answer to this one.
	for drained := false; !drained; {
		select {
		case _, ok := <-t.lines:
			if !ok {
				return contract.ApprovalResponse{}, errors.New("the terminal was closed")
			}
		default:
			drained = true
		}
	}

	always := false
	for _, c := range req.Offers() {
		always = always || c == contract.AllowAlways
	}
	var b strings.Builder
	title := req.Title
	if title == "" {
		title = "Allow " + req.ToolName + "?"
	}
	fmt.Fprintf(&b, "\n%s", title)
	if req.Tier != "" {
		fmt.Fprintf(&b, " [%s risk]", req.Tier)
	}
	b.WriteString("\n")
	if req.Message != "" {
		fmt.Fprintf(&b, "  %s\n", req.Message)
	}
	args := strings.TrimSpace(string(req.Args))
	if len(args) > 400 {
		args = args[:400] + "…"
	}
	fmt.Fprintf(&b, "  %s %s\n", req.ToolName, args)
	if always {
		fmt.Fprintf(&b, "  [y] allow once   [a] always allow (%s)   [n] deny (add a note after n): ", req.Rule)
	} else {
		b.WriteString("  [y] allow once   [n] deny (add a note after n): ")
	}
	if _, err := io.WriteString(t.out, b.String()); err != nil {
		return contract.ApprovalResponse{}, err
	}

	for {
		select {
		case <-ctx.Done():
			_, _ = io.WriteString(t.out, "\n")
			return contract.ApprovalResponse{}, ctx.Err()
		case line, ok := <-t.lines:
			if !ok {
				return contract.ApprovalResponse{}, errors.New("the terminal was closed")
			}
			answer, note, _ := strings.Cut(strings.TrimSpace(line), " ")
			switch strings.ToLower(answer) {
			case "y", "yes":
				return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
			case "a", "always":
				if always {
					return contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: req.Rule}, nil
				}
			case "", "n", "no":
				return contract.ApprovalResponse{Choice: contract.Deny, Message: strings.TrimSpace(note)}, nil
			}
			_, _ = io.WriteString(t.out, "  answer y, a or n: ")
		}
	}
}
