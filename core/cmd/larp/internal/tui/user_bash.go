package tui

import (
	"context"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// A command the person runs from the prompt (TUI-028): "!cmd" runs it in the working directory,
// as the bash tool would but without the permission layer (the person typed it) and without a
// timeout (esc or ctrl+c stops it), and records it in the conversation with Agent.AddBash, so the
// model sees it next turn. "!!cmd" keeps it from the model.

// userBash is a running "!" command.
type userBash struct {
	command string
	exclude bool
	agent   *agent.Agent // the session's agent when it started
	cancel  context.CancelFunc
	block   *block        // its output line in the transcript
	done    chan struct{} // closed when the command has ended

	mu     sync.Mutex
	output strings.Builder // the latest output, at most progressKeep bytes
	signal chan struct{}   // has output not yet shown (one pending wake-up)
	result chan userBashResult
}

type userBashResult struct {
	res contract.BashResult
	err error
}

// userBashOutputMsg says a running "!" command has new output; userBashDoneMsg that it ended.
type (
	userBashOutputMsg struct{ b *userBash }
	userBashDoneMsg   struct {
		b *userBash
		userBashResult
	}
)

// parseUserBash reads "!cmd" or "!!cmd": the command and whether to keep it from the model.
func parseUserBash(text string) (command string, exclude, ok bool) {
	if !strings.HasPrefix(text, "!") {
		return "", false, false
	}
	if rest, found := strings.CutPrefix(text, "!!"); found {
		return strings.TrimSpace(rest), true, true
	}
	return strings.TrimSpace(text[1:]), false, true
}

// runUserBash starts a "!" command.
func (m *tuiModel) runUserBash(text string) tea.Cmd {
	command, exclude, _ := parseUserBash(text)
	switch {
	case command == "":
		m.fail("usage: !<command> runs it in the shell (!!<command>: and keeps it from the model)")
		return nil
	case m.running:
		m.fail("a shell command can run once the agent is idle (esc aborts)")
		return nil
	case m.bash != nil:
		m.fail("a shell command is still running (esc stops it)")
		return nil
	}
	m.editor.setValue("")
	m.editor.menu = nil
	m.editor.remember(text)
	m.view.GotoBottom()
	ctx, cancel := context.WithCancel(m.ctx)
	b := &userBash{
		command: command, exclude: exclude, agent: m.agent, cancel: cancel, done: make(chan struct{}),
		signal: make(chan struct{}, 1), result: make(chan userBashResult, 1),
	}
	m.appendUser(userBashLine(command, exclude), 0)
	b.block = m.add(kindPlain, func(w int) string { return renderToolProgressLines(nil, w) })
	m.bash = b
	m.status = "running: " + command
	env := m.env
	go func() {
		defer close(b.done)
		res, err := builtin.RunUserBashStream(ctx, env, command, b.write)
		cancel()
		b.result <- userBashResult{res, err}
	}()
	m.refresh()
	return tea.Batch(b.wait(), m.spin.Tick)
}

// userBashLine is how a "!" command shows as the person's message.
func userBashLine(command string, exclude bool) string {
	if exclude {
		return "!!" + command
	}
	return "!" + command
}

// write keeps the latest output and wakes the program, once per batch of chunks.
func (b *userBash) write(chunk []byte) {
	b.mu.Lock()
	b.output.Write(chunk)
	if b.output.Len() > progressKeep {
		s := b.output.String()
		b.output.Reset()
		b.output.WriteString(s[len(s)-progressKeep/2:])
	}
	b.mu.Unlock()
	select {
	case b.signal <- struct{}{}:
	default:
	}
}

// wait returns the next message of the command: new output, or its end.
func (b *userBash) wait() tea.Cmd {
	return func() tea.Msg {
		select {
		case <-b.signal:
			return userBashOutputMsg{b}
		case r := <-b.result:
			return userBashDoneMsg{b, r}
		}
	}
}

// userBashOutput shows a running command's last lines.
func (m *tuiModel) userBashOutput(msg userBashOutputMsg) tea.Cmd {
	b := msg.b
	b.mu.Lock()
	lines := lastLines(b.output.String(), progressLines)
	b.mu.Unlock()
	b.block.set(func(w int) string { return renderToolProgressLines(lines, w) })
	m.refresh()
	return b.wait()
}

// userBashDone shows a finished command as the bash tool's result is shown, and records it.
func (m *tuiModel) userBashDone(msg userBashDoneMsg) {
	b := msg.b
	if m.bash == b {
		m.bash = nil
	}
	if msg.err != nil {
		b.block.set(func(w int) string { return renderToolResult(true, msg.err.Error(), 0, nil, w) })
		m.status = "the command did not run"
		m.refresh()
		return
	}
	rec := &contract.BashExecutionMessage{
		Command: b.command, Output: msg.res.Output, ExitCode: msg.res.ExitCode, Cancelled: msg.res.Cancelled,
		Truncated: msg.res.Truncated, FullOutputPath: msg.res.FullOutputPath, ExcludeFromContext: b.exclude,
	}
	m.addToolResult(userBashResultView(rec), b.block)
	if b.exclude {
		m.add(kindPlain, renderNotShown)
	}
	if err := b.agent.AddBash(rec); err != nil {
		m.appendError("shell", "the command ran but could not be recorded: "+err.Error())
	}
	switch {
	case b.exclude:
		m.status = "ran: not shown to the model"
	case rec.Cancelled:
		m.status = "command stopped"
	default:
		m.status = "ran: the model sees it with your next message"
	}
	m.refresh()
}

// userBashResultView is a recorded "!" command's result, for addToolResult: like a bash call's.
func userBashResultView(rec *contract.BashExecutionMessage) *toolResult {
	// The output is as the command wrote it: unlike the bash tool's, it has no status line to drop.
	return &toolResult{
		name: "bash", output: strings.TrimRight(rec.Output, "\n"), isErr: rec.Cancelled || (rec.ExitCode != nil && *rec.ExitCode != 0),
		bash: &bashDetails{ExitCode: rec.ExitCode, Aborted: rec.Cancelled, FullOutputPath: rec.FullOutputPath},
	}
}

// stopUserBash stops a running "!" command; it reports whether one was running.
func (m *tuiModel) stopUserBash() bool {
	if m.bash == nil {
		return false
	}
	m.bash.cancel()
	m.status = "stopping the command..."
	return true
}

// renderNotShown marks a "!!" command, which the model does not see.
func renderNotShown(width int) string {
	return "    " + tuiFaintStyle.Render(truncate("not shown to the model", max(width-5, 8)))
}

// appendUserBash shows a recorded "!" command (a resumed session) as it showed when it ran.
func (m *tuiModel) appendUserBash(rec *contract.BashExecutionMessage) {
	m.appendUser(userBashLine(rec.Command, rec.ExcludeFromContext), 0)
	m.addToolResult(userBashResultView(rec), nil)
	if rec.ExcludeFromContext {
		m.add(kindPlain, renderNotShown)
	}
}
