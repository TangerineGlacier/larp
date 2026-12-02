// Package tui is the larp binary's interactive mode (M7, D-071): a Bubble Tea program over an
// app.Runtime. It renders the agent's event stream (through teabridge) and forwards input; the
// agent, its session, model, credentials and permission layer are the runtime's (D-088, D-089). The
// permission layer's questions come here through teabridge's Approver (CORE-099).
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/subagent"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

type clipboardCopiedMsg struct {
	index int
	lines int
	err   error
}

// tuiState is what the status bar's pill shows.
type tuiState int

const (
	stateReady tuiState = iota
	stateWorking
	stateAborted
	stateError
)

// lastKind is the kind of the last thing appended to the transcript, which decides spacing and labels.
type lastKind int

const (
	blockNone lastKind = iota
	blockUser
	blockAssistant
	blockOther
)

// subMsg is a message from one generation of the event subscription. A session switch starts a new
// generation; messages from an older one (its last ClosedMsg) are dropped.
type subMsg struct {
	gen int
	msg tea.Msg
}

type tuiModel struct {
	// limitNote is what the last run's end at the turn limit said, and limitAt how many messages the
	// conversation held then: /export adds the note while nothing has been said since (ISSUES.md #20).
	limitNote string
	limitAt   int
	// noted holds the classifier problems already shown, so each is said once.
	noted map[string]bool
	// mouseOff gives the mouse back to the terminal, for selecting text (/mouse off).
	mouseOff bool
	// sel is the text selected with the mouse, click the last click (selection.go).
	sel   *selection
	click clickState
	ctx   context.Context
	rt    *app.Runtime
	agent *agent.Agent // rt.Agent(), read again after a session switch
	sub   *teabridge.Sub
	gen   int // the subscription's generation
	env   contract.ExecEnv
	done  chan struct{} // closed when the program ends

	warnings *Warnings // the engine's warnings, for the status bar (TUI-007); nil in tests

	// approver sends the permission layer's questions to the program; each session's agent gets it.
	approver contract.Approver
	// dialogs are the approval questions waiting for an answer; the first one is shown.
	dialogs      []*approvalDialog
	picker       *picker       // the model or provider picker, if open
	keyEntry     *keyEntry     // the API key prompt, if open
	providerForm *providerForm // /providers' set-up form, if open (TUI-033)

	view   scroller
	editor *editor
	spin   spinner.Model

	steering, followUp int                   // queued messages (QueueUpdate)
	phase              string                // "RETRY" or "COMPACT" while one is under way
	usage              contract.Usage        // the session's usage so far
	ctxUsage           contract.ContextUsage // the context the next request would carry

	blocks       []*block // the transcript, re-rendered for each width (transcript.go)
	codeBlocks   []codeBlock
	copyFn       func(string) error
	stream       strings.Builder
	think        thinking                     // the streaming message's reasoning (TUI-018)
	streamOut    streamRender                 // the streaming text's last rendering (TUI-015)
	streamTick   bool                         // a tick is on its way to render the streaming text again
	resizeGen    int                          // the latest resize of a long session, waiting to settle
	activeTools  map[string]*block            // a running tool call's progress line
	toolArgs     map[string]json.RawMessage   // a running tool call's arguments (a new file's diff)
	toolOut      map[string]*strings.Builder  // a running tool call's latest output (TUI-019)
	children     map[string][]subagent.Status // a running subagent call's children (TUI-023)
	viewing      *viewer                      // a read-only transcript shown instead (/children, /jobs)
	confirm      *confirm                     // a yes/no question in place of the editor
	settings     *settingsView                // /settings, when open (TUI-021)
	hideThinking bool                         // settings: tui.showThinking off
	expandOutput bool                         // settings: tui.expandOutput on
	pendingMsgs  []string
	md           *markdownRenderer
	last         lastKind
	chatted      bool // something was said in this session: the start screen gives way

	width         int
	height        int
	status        string
	state         tuiState
	running       bool
	quitting      bool
	pickSession   bool      // open the /resume list at start (Options.PickSession)
	bash          *userBash // a running "!" command (TUI-028)
	lastEvent     time.Time // when the agent's last event arrived, to see a model gone quiet
	stalled       bool      // the status says the model has gone quiet
	skipNoted     bool      // this session has shown that automatic compaction found nothing to do
	manualCompact bool      // a /compact is under way: its result goes in the transcript (TUI-029)
	compactNoted  bool      // the engine explained the /compact's outcome (skipped, failed)
	compactFrom   int       // the context's tokens when the compaction under way started
	quitArm       int       // a ctrl+c's generation until quitWindow passes; 0 when none is pending
	quitGen       int       // the last generation given, so a late disarm does not end a newer press
}

// quitWindow is how long after a ctrl+c another one quits.
const quitWindow = 2 * time.Second

// quitHint is the status a first ctrl+c leaves.
const quitHint = "press ctrl+c again to quit"

// quitDisarmMsg ends the quitWindow of the ctrl+c with generation gen.
type quitDisarmMsg struct{ gen int }

// interrupt handles ctrl+c: the first one stops the run, if one is going, and arms a second;
// a second within quitWindow quits.
func (m *tuiModel) interrupt() tea.Cmd {
	if m.quitArm != 0 {
		return m.quit()
	}
	m.quitGen++
	m.quitArm = m.quitGen
	switch {
	case m.running && m.agent.Abort():
		m.status = "aborting... " + quitHint
	case m.stopUserBash():
		m.status = "stopping the command... " + quitHint
	default:
		m.status = quitHint
	}
	gen := m.quitGen
	return tea.Tick(quitWindow, func(time.Time) tea.Msg { return quitDisarmMsg{gen: gen} })
}

func newTUIModel(ctx context.Context, rt *app.Runtime, initial []string) *tuiModel {
	a := rt.Agent()
	m := &tuiModel{
		ctx:         ctx,
		rt:          rt,
		agent:       a,
		sub:         teabridge.Subscribe(a, teabridge.Coalesce(16*time.Millisecond)),
		env:         rt.Env(),
		done:        make(chan struct{}),
		view:        newTranscriptView(),
		editor:      newEditor(),
		spin:        spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(colTool))),
		activeTools: make(map[string]*block),
		toolArgs:    make(map[string]json.RawMessage),
		toolOut:     make(map[string]*strings.Builder),
		children:    make(map[string][]subagent.Status),
		copyFn:      clipboard.WriteAll,
		md:          newMarkdownRenderer(76),
		pendingMsgs: append([]string(nil), initial...),
		width:       80,
		height:      24,
		status:      "ready",
	}
	m.useDisplaySettings()
	m.seedHistory(a.Messages())
	if n := rt.Notice(); n != "" {
		m.appendInfo(n)
	}
	m.noteClassifierProblems()
	m.refreshStats()
	m.refresh()
	return m
}

// next waits for the subscription's next message, tagged with its generation.
func (m *tuiModel) next() tea.Cmd {
	sub, gen := m.sub, m.gen
	return func() tea.Msg { return subMsg{gen: gen, msg: sub.Next()()} }
}

// refreshStats reads the session's usage and context size for the footer.
func (m *tuiModel) refreshStats() {
	m.usage = m.rt.SessionUsage()
	m.ctxUsage = m.agent.ContextUsage()
}

// Options says how Run starts.
type Options struct {
	// Initial messages are sent in turn, as if typed.
	Initial []string
	// Warnings, if not nil, carries the engine's warnings to the status bar.
	Warnings *Warnings
	// PickSession opens the list of the directory's sessions to resume, as /resume does
	// (larp --resume without a session ID).
	PickSession bool
}

// Run runs the TUI on rt until the person quits.
func Run(ctx context.Context, rt *app.Runtime, opts Options) error {
	m := newTUIModel(ctx, rt, opts.Initial)
	m.warnings = opts.Warnings
	m.pickSession = opts.PickSession
	defer m.close()
	p := tea.NewProgram(m)
	// The agent was built before the program existed: questions from the permission layer and the
	// decision hooks come here from now on, also for the agents of later sessions (switched).
	m.approver = teabridge.NewApprover(p)
	rt.Agent().SetApprover(m.approver)
	defer func() { m.rt.Agent().SetApprover(nil) }()
	_, err := p.Run()
	return err
}

// close stops the event subscription. It may be called more than once.
func (m *tuiModel) close() {
	if b := m.bash; b != nil { // a "!" command must not outlive the program
		b.cancel()
		<-b.done
	}
	m.sub.Close()
	select {
	case <-m.done:
	default:
		close(m.done)
	}
}

// quit aborts any run and ends the program.
func (m *tuiModel) quit() tea.Cmd {
	m.quitting = true
	for _, d := range m.dialogs {
		d.reply(contract.ApprovalResponse{Choice: contract.Deny})
	}
	m.dialogs = nil
	m.agent.Abort()
	m.close()
	return tea.Quit
}

// seedHistory renders a session's messages as the live run rendered them (TUI-020): the same
// labels, reasoning, replies, call lines and results, each result under its call. Durations are
// the recorded ones; a call that never got a result says so.
func (m *tuiModel) seedHistory(msgs contract.Messages) {
	args := map[string]json.RawMessage{} // tool call ID → arguments, for a new file's diff
	slots := map[string]*block{}         // tool call ID → the line its result goes in
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case *contract.UserMessage:
			text, n := msg.Content.Text(), imageCount(msg.Content)
			if text != "" || n > 0 {
				m.appendUser(text, n)
			}
			if text != "" && m.viewing == nil {
				m.editor.remember(text)
			}
		case *contract.AssistantMessage:
			m.appendReasoning(msg.Content, 0)
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
			for _, b := range msg.Content {
				tc, ok := b.(*contract.ToolCallBlock)
				if !ok {
					continue
				}
				args[tc.ID] = tc.Args
				m.startAssistantBlock()
				name, a := tc.Name, tc.Args
				m.add(kindPlain, func(w int) string { return renderToolStart(name, a, w) })
				slots[tc.ID] = m.add(kindPlain, renderNoResult)
			}
		case *contract.BashExecutionMessage:
			m.appendUserBash(msg)
		case *contract.ToolResultMessage:
			m.startAssistantBlock()
			r := contract.ToolResult{Content: msg.Content, Details: msg.Details, IsError: msg.IsError}
			m.addToolResult(newToolResult(msg.ToolName, args[msg.ToolCallID], r, msg.DurationMs), slots[msg.ToolCallID])
			delete(slots, msg.ToolCallID)
		}
	}
}

// renderNoResult is the result line of a call that was never answered (the run was aborted).
func renderNoResult(width int) string {
	return tuiFaintStyle.Render("  ⎿ ") + tuiStatusStyle.Render(truncate("no result (the run stopped first)", width-6))
}

// Init implements tea.Model: it starts the event wait and sends the first message.
func (m *tuiModel) Init() tea.Cmd {
	cmds := []tea.Cmd{m.next(), textarea.Blink, m.waitWarnings()}
	if _, forced := forcedTheme(); !forced {
		cmds = append(cmds, tea.RequestBackgroundColor) // dark or light palette (TUI-016)
	}
	if m.pickSession {
		m.pickSession = false
		m.openSessionPicker(true)
	}
	if len(m.pendingMsgs) > 0 {
		msg := m.pendingMsgs[0]
		m.pendingMsgs = m.pendingMsgs[1:]
		m.sendPrompt(msg)
		cmds = append(cmds, m.spin.Tick)
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model.
func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.view.SetWidth(msg.Width)
		m.layout()
		m.editor.setWidth(msg.Width)
		m.picker.setWidth(msg.Width)
		m.keyEntry.setWidth(msg.Width)
		if m.providerForm != nil {
			m.providerForm.input.SetWidth(max(msg.Width-8, 10))
		}
		if len(m.blocks) > resizeDebounceBlocks {
			// A long session re-renders once the window stops changing; meanwhile the visible
			// lines are clipped to the new width (TUI-015).
			m.resizeGen++
			gen := m.resizeGen
			return m, tea.Tick(resizeSettle, func(time.Time) tea.Msg { return resizedMsg(gen) })
		}
		m.refresh() // every block re-renders for the new width
		return m, nil

	case resizedMsg:
		if int(msg) == m.resizeGen {
			m.refresh()
		}
		return m, nil

	case streamTickMsg:
		m.streamTick = false
		m.refresh()
		return m, m.streamTickCmd()

	case tea.BackgroundColorMsg:
		m.applyBackground(msg.IsDark())
		return m, nil

	case warningsMsg:
		m.showWarnings(msg)
		return m, m.waitWarnings()

	case userBashOutputMsg:
		return m, m.userBashOutput(msg)

	case userBashDoneMsg:
		m.userBashDone(msg)
		return m, nil

	case providerModelsMsg:
		m.providerModels(msg)
		return m, nil

	case externalEditorDoneMsg:
		m.externalEditorDone(msg)
		m.layout()
		return m, nil

	case decideTestMsg:
		m.showDecideTest(msg)
		return m, nil

	case exportCopiedMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("copied the conversation via terminal (system clipboard: %v)", msg.err)
		} else {
			m.status = fmt.Sprintf("copied the conversation as Markdown (%d lines)", msg.lines)
		}
		return m, nil

	case clipboardCopiedMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("copied code #%d via terminal (system clipboard: %v)", msg.index, msg.err)
		} else {
			m.status = fmt.Sprintf("copied code #%d (%d lines)", msg.index, msg.lines)
		}
		return m, nil

	case teabridge.ApprovalRequestMsg:
		m.openApproval(msg)
		return m, nil

	case teabridge.ApprovalEndedMsg:
		why := "approval cancelled"
		if msg.TimedOut {
			why = "approval timed out: denied"
		}
		m.dropApproval(msg.ToolCallID, why)
		return m, nil

	case imagePastedMsg:
		switch {
		case msg.att != nil:
			m.addAttachment(msg.att)
		case errors.Is(msg.err, errNoClipboardImage):
			m.status = "nothing to paste: the clipboard holds no image"
		case msg.err != nil:
			m.status = "image: " + msg.err.Error()
		}
		return m, nil

	case subMsg:
		if msg.gen != m.gen {
			return m, nil // from the subscription of a session switched away from
		}
		return m.Update(msg.msg)

	case teabridge.EventMsg:
		wasRunning := m.running
		m.lastEvent = time.Now()
		if m.stalled {
			m.stalled = false
			m.status = "the model is responding again"
		}
		m.apply(msg.Event)
		m.refresh()
		cmds := []tea.Cmd{m.next(), m.streamTickCmd()}
		if !wasRunning && m.running {
			cmds = append(cmds, m.spin.Tick)
		}
		return m, tea.Batch(cmds...)

	case teabridge.ClosedMsg:
		m.running = false
		return m, nil

	case tea.MouseWheelMsg:
		// The wheel scrolls the transcript (or moves through an open picker or a long approval
		// question), never the terminal.
		if len(m.dialogs) > 0 {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.scrollApproval(m.dialogs[0], -3)
			case tea.MouseWheelDown:
				m.scrollApproval(m.dialogs[0], 3)
			}
			return m, nil
		}
		if m.picker != nil {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.picker.move(-1)
			case tea.MouseWheelDown:
				m.picker.move(1)
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.view, cmd = m.view.Update(msg)
		return m, cmd

	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		cmd, _ := m.mouseSelect(msg)
		return m, cmd

	case selectionCopiedMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("copied %d characters via the terminal (system clipboard: %v)", msg.chars, msg.err)
		} else {
			m.status = fmt.Sprintf("copied %d characters", msg.chars)
		}
		return m, nil

	case tea.MouseMsg:
		return m, nil // anything else: nothing to do

	case spinner.TickMsg:
		if !m.running && m.bash == nil {
			return m, nil
		}
		m.checkStall()
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case quitDisarmMsg:
		if msg.gen == m.quitArm {
			m.quitArm = 0
			m.status = strings.TrimSuffix(strings.TrimSuffix(m.status, quitHint), " · ")
			m.status = strings.TrimSpace(m.status)
		}
		return m, nil

	case tea.KeyPressMsg:
		if m.sel != nil && msg.String() != "pgup" && msg.String() != "pgdown" {
			m.sel = nil // typing ends a selection, as in a terminal
		}
		if msg.String() == "ctrl+c" {
			return m, m.interrupt()
		}
		if len(m.dialogs) > 0 {
			cmd, _ := m.approvalKey(msg)
			return m, cmd
		}
		if m.confirm != nil {
			return m, m.confirmKey(msg)
		}
		if m.keyEntry != nil {
			return m, m.keyEntryKey(msg)
		}
		if m.providerForm != nil {
			return m, m.providerFormKey(msg)
		}
		if m.picker != nil {
			return m, m.pickerKey(msg)
		}
		if m.settings != nil {
			return m, m.settingsKey(msg)
		}
		if m.viewing != nil {
			return m, m.viewerKey(msg)
		}
		switch msg.String() {
		case "shift+tab":
			m.cyclePermissionMode()
			return m, nil
		case "ctrl+l":
			return m, func() tea.Msg { return tea.ClearScreen() } // redraw, e.g. after something scribbled on the terminal
		case "ctrl+t":
			m.cycleThinking()
			return m, nil
		case "ctrl+y":
			return m, m.copyCodeBlock(0)
		case "ctrl+o":
			m.toggleLatest()
			return m, nil
		case "ctrl+g":
			return m, m.openExternalEditor()
		case "pgup", "pgdown":
			var cmd tea.Cmd
			m.view, cmd = m.view.Update(msg)
			return m, cmd
		}
		if cmd, handled := m.editorKey(msg); handled {
			return m, cmd
		}
		if msg.String() == "esc" && m.running {
			m.agent.Abort()
			m.status = "aborting..."
		} else if msg.String() == "esc" {
			m.stopUserBash()
		}
		return m, nil
	case tea.PasteMsg:
		// A paste goes where typing would: an open question takes none, and the key prompt and a
		// picker's filter come before the editor (a key pasted into /login must not land in it).
		switch {
		case len(m.dialogs) > 0:
			return m, nil
		case m.keyEntry != nil:
			var cmd tea.Cmd
			m.keyEntry.input, cmd = m.keyEntry.input.Update(msg)
			return m, cmd
		case m.providerForm != nil:
			f := m.providerForm
			if f.step != stepNeedsKey {
				var cmd tea.Cmd
				f.input, cmd = f.input.Update(msg)
				return m, cmd
			}
			return m, nil
		case m.picker != nil:
			return m, m.pickerInput(msg)
		case strings.TrimSpace(msg.Content) == "":
			// cmd+v with an image and no text on the clipboard pastes nothing: read the image (TUI-022).
			return m, readClipboardImage(false)
		}
		if paths := imagePaths(msg.Content, m.cwd()); paths != nil {
			m.attachFiles(paths) // a dragged-in image file
			return m, nil
		}
	}

	// Anything else (a text paste, the cursor's blink) is the editor's.
	var cmd tea.Cmd
	before := m.editor.value()
	m.editor.ta, cmd = m.editor.ta.Update(msg)
	if m.editor.value() != before {
		m.editor.complete(m.completions())
	}
	return m, cmd
}

func (m *tuiModel) handleSubmit() tea.Cmd {
	text := strings.TrimSpace(m.editor.value())
	if text == "" && len(m.editor.images) == 0 {
		return nil
	}
	if _, _, ok := parseUserBash(text); ok {
		return m.runUserBash(text)
	}
	if m.bash != nil && !isCommand(text) {
		m.fail("a shell command is still running (esc stops it)")
		return nil
	}
	if text != "" && isCommand(text) {
		m.editor.setValue("")
		m.editor.menu = nil
		m.editor.remember(text)
		if !keepsScroll(text) {
			m.view.GotoBottom() // before the command: it may scroll (/help shows its start)
		}
		cmd, _ := m.runCommand(text)
		return cmd // attached images wait for the next message
	}
	if len(m.editor.images) > 0 {
		if p := m.agent.Provider(); p != nil && !p.Info().SupportsImages {
			m.status = p.Info().ID + " cannot see images: /model to switch, or backspace to drop them"
			return nil
		}
	}
	images := m.takeImages()
	m.editor.setValue("")
	m.editor.menu = nil
	if text != "" {
		m.editor.remember(text)
	}
	m.view.GotoBottom() // whatever comes next belongs at the bottom
	if m.running {
		if _, _, err := m.agent.Steer(m.ctx, withImages(m.attachMentions(text), images)); err != nil {
			m.appendError("steer error", err.Error())
			m.refresh()
		}
		return nil
	}
	m.sendPrompt(text, images...)
	if m.running {
		return m.spin.Tick
	}
	return nil
}

// queueFollowUp queues what is typed to run when the agent would otherwise stop (alt+enter).
func (m *tuiModel) queueFollowUp() tea.Cmd {
	text := strings.TrimSpace(m.editor.value())
	if text == "" {
		return nil
	}
	m.editor.setValue("")
	m.editor.menu = nil
	m.editor.remember(text)
	if _, _, err := m.agent.FollowUp(m.ctx, withImages(m.attachMentions(text), m.takeImages())); err != nil {
		m.appendError("follow-up error", err.Error())
		m.refresh()
		return nil
	}
	m.status = "follow-up queued"
	return nil
}

// takeImages empties the editor's attachments, returning them.
func (m *tuiModel) takeImages() []*attachment {
	images := m.editor.images
	m.editor.images = nil
	return images
}

// withImages is a message's content: its text, then its images.
func withImages(text string, images []*attachment) contract.Blocks {
	var c contract.Blocks
	if text != "" {
		c = append(c, &contract.TextBlock{Text: text})
	}
	for _, a := range images {
		c = append(c, a.block())
	}
	return c
}

func (m *tuiModel) sendPrompt(text string, images ...*attachment) {
	expanded := text
	if text != "" {
		var err error
		if expanded, err = m.rt.Expand(m.ctx, text); err != nil {
			m.appendError("skill error", err.Error())
			m.editor.images = images // keep them for another try
			m.refresh()
			return
		}
	}
	m.running, m.lastEvent = true, time.Now()
	m.state = stateWorking
	m.status = "starting"
	if _, err := m.agent.Prompt(m.ctx, withImages(m.attachMentions(expanded), images)); err != nil {
		m.running = false
		m.state = stateError
		m.status = "error"
		m.appendError("error", err.Error())
		m.refresh()
	}
}

func (m *tuiModel) apply(e contract.Event) {
	switch e := e.(type) {
	case *contract.AgentStart:
		m.running, m.lastEvent = true, time.Now()
		m.state = stateWorking
		m.status = "starting"
	case *contract.TurnStart:
		m.phase = ""
		m.status = fmt.Sprintf("turn %d", e.Turn)
	case *contract.MessageStart:
		m.phase = ""
		m.think.reset()
	case *contract.QueueUpdate:
		m.steering, m.followUp = e.Steering, e.FollowUp
	case *contract.UsageReport:
		m.refreshStats()
	case *contract.ThinkingDelta:
		m.status = "thinking"
		m.think.add(e.Delta, time.Now())
	case *contract.TextDelta:
		m.think.stop(time.Now())
		m.stream.WriteString(e.Delta)
		m.status = "writing"
	case *contract.ToolExecutionStart:
		m.status = "running " + e.ToolName
		m.startAssistantBlock()
		name, args := e.ToolName, e.Args
		m.add(kindPlain, func(w int) string { return renderToolStart(name, args, w) })
		m.activeTools[e.ToolCallID] = m.add(kindPlain, func(w int) string { return renderToolProgress("", w) })
		m.toolArgs[e.ToolCallID] = args
		m.toolOut[e.ToolCallID] = &strings.Builder{}
	case *contract.ToolExecutionUpdate:
		if st, ok := childStatus(e.Update); ok {
			m.updateChild(e.ToolCallID, st)
			break
		}
		if b, ok := m.activeTools[e.ToolCallID]; ok {
			if buf := m.toolOut[e.ToolCallID]; buf != nil && e.Update.Chunk != "" {
				buf.WriteString(e.Update.Chunk)
				if buf.Len() > progressKeep { // only the latest lines are shown
					tail := buf.String()[buf.Len()-progressKeep/2:]
					buf.Reset()
					buf.WriteString(tail)
				}
				lines := lastLines(buf.String(), progressLines)
				b.set(func(w int) string { return renderToolProgressLines(lines, w) })
			} else if preview := lastNonEmptyLine(e.Update.Message); preview != "" {
				b.set(func(w int) string { return renderToolProgress(preview, w) })
			}
		}
	case *contract.ToolExecutionEnd:
		tr := newToolResult(e.ToolName, m.toolArgs[e.ToolCallID], e.Result, e.DurationMs)
		delete(m.toolArgs, e.ToolCallID)
		delete(m.toolOut, e.ToolCallID)
		delete(m.children, e.ToolCallID)
		m.addToolResult(tr, m.activeTools[e.ToolCallID])
		delete(m.activeTools, e.ToolCallID)
	case *contract.MessageEnd:
		switch msg := e.Message.(type) {
		case *contract.UserMessage:
			m.appendUser(msg.Content.Text(), imageCount(msg.Content))
		case *contract.AssistantMessage:
			m.stream.Reset()
			m.think.stop(time.Now())
			m.appendReasoning(msg.Content, m.think.took())
			m.think.reset()
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
			if label, why := replyNotice(msg); why != "" {
				m.appendError(label, why)
			}
		}
	case *contract.DecisionMade:
		m.showDecision(e)
	case *contract.ApprovalResolved:
		m.dropApproval(e.ToolCallID, "") // answered elsewhere, timed out, or aborted
	case *contract.ProviderRetry:
		m.phase = "RETRY"
		m.status = fmt.Sprintf("retry %d in %.1fs: %s", e.Attempt, float64(e.DelayMs)/1000, firstLine(e.Error.Message))
	case *contract.CompactionStart:
		m.phase = "COMPACT"
		m.compactFrom = e.TokensBefore
		m.status = fmt.Sprintf("compacting (%s, %s tokens)", e.Reason, shortTokens(int64(e.TokensBefore)))
	case *contract.CompactionEnd:
		m.phase = ""
		if e.Aborted {
			m.status = "compaction aborted"
		} else {
			m.status = "compacted to " + shortTokens(int64(e.TokensAfter)) + " tokens"
		}
		if m.manualCompact {
			switch {
			case e.Aborted:
				m.appendInfo("Compaction aborted: the context is as it was.")
			case m.compactNoted: // the engine said why already
			case e.TokensAfter >= m.compactFrom:
				m.appendInfo(fmt.Sprintf("Nothing to compact yet: the context (%s tokens) is all recent.", shortTokens(int64(m.compactFrom))))
			default:
				m.appendInfo(fmt.Sprintf("Compacted the context: %s → %s tokens. The transcript above stays on screen.",
					shortTokens(int64(m.compactFrom)), shortTokens(int64(e.TokensAfter))))
			}
		}
	case *contract.ErrorEvent:
		switch {
		case m.manualCompact && e.Code == "compaction_skipped":
			m.appendInfo(e.Message) // the answer to /compact, not a failure
			m.compactNoted = true
		case m.manualCompact && strings.HasPrefix(e.Code, "compaction_"):
			m.appendError("compact", e.Message)
			m.compactNoted = true
		case e.Code == "compaction_skipped": // automatic: nothing lost, so a note, once a session
			if !m.skipNoted {
				m.skipNoted = true
				m.appendInfo(compactionSkippedNote(e.Message, m.agent.ContextUsage().ContextWindow))
			}
		case e.Source == contract.SourceProvider && e.Fatal:
			m.appendError(providerErrorText(e.Code, e.Message))
		default:
			m.appendError("error", e.Message)
		}
	case *contract.AgentEnd:
		m.running = false
		m.manualCompact, m.compactNoted = false, false
		m.phase = ""
		m.steering, m.followUp = 0, 0
		clear(m.activeTools)
		clear(m.toolArgs)
		clear(m.toolOut)
		clear(m.children)
		switch e.Reason {
		case contract.EndAborted:
			m.state = stateAborted
		case contract.EndError:
			m.state = stateError
		default:
			m.state = stateReady
		}
		if e.Turns > 0 || !strings.HasPrefix(m.status, "compacted to ") {
			// A compaction-only run (/compact) keeps its "compacted to" status.
			m.status = fmt.Sprintf("%s · %d turns · %s in / %s out", e.Reason, e.Turns, shortTokens(e.Usage.InputTokens), shortTokens(e.Usage.OutputTokens))
		}
		if m.quitArm != 0 {
			m.status += " · " + quitHint // the run a ctrl+c stopped ended; a second one still quits
		}
		if e.Reason == contract.EndMaxTurns {
			note := fmt.Sprintf("Stopped after %s, the most one message may take. Say \"continue\" to go on, "+
				"or raise Max turns in /settings (maxTurns).", plural(e.Turns, "turn"))
			m.appendError("turn limit", note)
			m.limitNote, m.limitAt = note, len(m.agent.Messages())
		}
		m.refreshStats()
		if len(m.pendingMsgs) > 0 && e.Reason == contract.EndCompleted {
			next := m.pendingMsgs[0]
			m.pendingMsgs = m.pendingMsgs[1:]
			m.sendPrompt(next)
		}
	}
}

// gap separates a new block from the one before it.
func (m *tuiModel) gap() {
	if len(m.blocks) > 0 {
		m.add(kindPlain, fixed(""))
	}
}

func (m *tuiModel) appendUser(text string, images int) {
	m.chatted = true
	m.gap()
	m.add(kindPlain, func(w int) string { return renderUser(text, images, w) })
	m.last = blockUser
}

// startAssistantBlock labels the reply the first time something of it (text or a tool call) appears.
func (m *tuiModel) startAssistantBlock() {
	m.chatted = true
	if m.last == blockAssistant {
		return
	}
	m.gap()
	m.add(kindLabel, fixed(assistantLabel()))
	m.last = blockAssistant
}

func (m *tuiModel) appendError(label, msg string) {
	m.gap()
	m.add(kindPlain, func(w int) string { return renderError(label, msg, w) })
	m.last = blockOther
}

// appendNote adds a line saying why a command did not run (TUI-024).
func (m *tuiModel) appendNote(text string) {
	m.gap()
	m.add(kindPlain, func(w int) string { return renderNote(text, w) })
	m.last = blockOther
}

// appendInfo adds a note from larp itself (command results, hints).
func (m *tuiModel) appendInfo(text string) {
	m.gap()
	m.add(kindPlain, func(w int) string { return renderInfo(text, w) })
	m.last = blockOther
}

func (m *tuiModel) appendAssistantMarkdown(text string) {
	m.startAssistantBlock()
	if !m.afterLabel() {
		m.add(kindPlain, fixed("")) // text after this reply's tool calls
	}
	base := len(m.codeBlocks) + 1
	_, blocks := splitFencedCodeBlocks(text)
	m.codeBlocks = append(m.codeBlocks, blocks...)
	m.add(kindMarkdown, m.markdown(text, base))
}

// afterLabel reports whether the transcript ends with the assistant label.
func (m *tuiModel) afterLabel() bool {
	return len(m.blocks) > 0 && m.blocks[len(m.blocks)-1].kind == kindLabel
}

func (m *tuiModel) copyCodeBlock(index int) tea.Cmd {
	all := m.codeBlocks
	if m.stream.Len() > 0 {
		_, streaming := splitFencedCodeBlocks(m.stream.String())
		if len(streaming) > 0 {
			all = append(append([]codeBlock(nil), all...), streaming...)
		}
	}
	if len(all) == 0 {
		m.fail("no code blocks to copy")
		return nil
	}
	if index == 0 {
		index = len(all)
	}
	if index < 1 || index > len(all) {
		m.fail(fmt.Sprintf("code block #%d not found (1..%d)", index, len(all)))
		return nil
	}
	code := all[index-1].code
	lineCount := strings.Count(code, "\n") + 1
	copyFn := m.copyFn
	sysCmd := func() tea.Msg {
		var err error
		if copyFn != nil {
			err = copyFn(code)
		}
		return clipboardCopiedMsg{index: index, lines: lineCount, err: err}
	}
	return tea.Batch(tea.SetClipboard(code), sysCmd)
}

func (m *tuiModel) refresh() {
	lines := m.transcriptLines(m.width)
	if live := m.liveTail(); len(live) > 0 {
		// Laid out as the finished message will be.
		if m.last != blockAssistant {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, assistantLabel())
		} else if !m.afterLabel() && m.stream.Len() > 0 && m.think.text.Len() == 0 {
			lines = append(lines, "")
		}
		for _, l := range live {
			lines = append(lines, fitLines(strings.Split(l, "\n"), m.width)...)
		}
	}
	// Follow new output only when the transcript is already at the bottom: someone who scrolled up
	// to read keeps their place until they scroll back down or send something.
	follow := m.view.AtBottom()
	m.view.SetContentLines(lines)
	if follow {
		m.view.GotoBottom()
	}
}

// liveTail is the message being streamed: its reasoning (streaming, or collapsed once text
// follows), then its text.
func (m *tuiModel) liveTail() []string {
	var out []string
	if t := m.think.text.String(); t != "" && !m.hideThinking {
		if m.stream.Len() == 0 {
			out = append(out, renderThinkingLive(t, m.width))
		} else {
			out = append(out, renderThinkingCollapsed(&contract.ThinkingBlock{Thinking: t}, m.think.took(), m.width))
		}
	}
	if m.stream.Len() > 0 {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, m.streamRendered())
	}
	return out
}

// bottom renders what sits between the transcript and the status bar: the approval question, the
// API key prompt, or the input.
func (m *tuiModel) bottom() string {
	switch {
	case len(m.dialogs) > 0:
		return m.approvalView()
	case m.keyEntry != nil:
		return m.keyEntry.view(m.width)
	case m.providerForm != nil:
		return m.providerForm.view(m.width)
	case m.confirm != nil:
		return m.confirmBar()
	case m.viewing != nil:
		return m.viewerBar()
	case m.picker != nil || m.settings != nil:
		return "" // the picker has its own filter; an idle input under it only confuses
	}
	frame := tuiInputFrame.Width(max(m.width, 12))
	if m.running {
		frame = frame.BorderForeground(colFaint)
	}
	var parts []string
	if menu := m.editor.menuView(m.width); menu != "" {
		parts = append(parts, menu)
	}
	if line := m.imagesLine(); line != "" {
		parts = append(parts, line)
	}
	if m.steering+m.followUp > 0 {
		var q []string
		if m.steering > 0 {
			q = append(q, plural(m.steering, "steering message"))
		}
		if m.followUp > 0 {
			q = append(q, plural(m.followUp, "follow-up"))
		}
		parts = append(parts, tuiFaintStyle.Render(" queued: "+strings.Join(q, " · ")))
	}
	return strings.Join(append(parts, frame.Render(m.editor.ta.View())), "\n")
}

// layout gives the transcript (or the picker) the rows the header, the bottom and the status bar
// leave.
func (m *tuiModel) layout() {
	h := max(m.height-3-lipgloss.Height(m.bottom()), 1) // header, status bar, footer
	if h != m.view.Height() {
		follow := m.view.AtBottom()
		m.view.SetHeight(h)
		if follow {
			m.view.GotoBottom()
		}
	}
	m.picker.setHeight(h)
}

// View implements tea.Model.
func (m *tuiModel) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	m.layout() // before rendering the transcript: the bottom (menu, editor, dialog) may have changed size
	var hints string
	switch {
	case len(m.dialogs) > 0:
		hints = m.approvalHints()
	case m.keyEntry != nil:
		hints = keyHints("enter", "save", "esc", "cancel")
	case m.providerForm != nil && m.providerForm.step == stepModel:
		hints = keyHints("enter", "next (empty: every model listed)", "esc", "cancel")
	case m.providerForm != nil && m.providerForm.step == stepOption:
		hints = keyHints("enter", "next (empty: the default)", "esc", "cancel")
	case m.providerForm != nil && m.providerForm.step == stepNeedsKey:
		hints = keyHints("y", "it needs a key", "n", "it takes none", "esc", "cancel")
	case m.providerForm != nil:
		hints = keyHints("enter", "next", "esc", "cancel")
	case m.confirm != nil:
		hints = keyHints("y", "yes", "any key", "no")
	case m.settings != nil && m.picker == nil:
		hints = keyHints("esc", "close")
	case m.viewing != nil && m.picker == nil:
		hints = keyHints("esc", "return", "↑↓", "scroll", "^o", "expand")
	case m.picker != nil && m.picker.kind == pickModel:
		hints = keyHints("↑↓", "move", "←→", "thinking", "tab", "all models", "enter", "switch", "esc", "close")
	case m.picker != nil:
		hints = keyHints("↑↓", "move", "enter", "select", "esc", "close")
	case len(m.editor.menu) > 0:
		hints = keyHints("tab", "complete", "↑↓", "choose", "esc", "close")
	case m.running:
		hints = keyHints("enter", "steer", "⌥enter", "follow-up", "esc", "abort", "⇧tab", "permissions")
	case m.bash != nil:
		hints = keyHints("esc", "stop the command", "^c", "stop")
	case strings.HasPrefix(m.editor.value(), "!!"):
		hints = keyHints("enter", "run in the shell", "", "the model will not see it")
	case strings.HasPrefix(m.editor.value(), "!"):
		hints = keyHints("enter", "run in the shell", "", "the model sees it next turn", "!!", "keep it from the model")
	case m.hasCollapsible():
		hints = keyHints("enter", "send", "^o", "expand", "/help", "commands", "⇧tab", "permissions")
	default:
		hints = keyHints("enter", "send", "⇧enter", "newline", "/help", "commands", "⇧tab", "permissions")
	}
	status := m.status
	if m.running {
		status = m.spin.View() + " " + status
	}
	if !m.view.AtBottom() && m.picker == nil {
		status += tuiFaintStyle.Render(fmt.Sprintf(" · scrolled up (%.0f%%), pgdn or wheel to follow", m.view.ScrollPercent()*100))
	}
	label, color := m.pill()
	body := m.view.View()
	if m.sel != nil && !m.showSplash() && m.picker == nil && m.settings == nil {
		body = m.highlightSelection(body)
	}
	switch {
	case m.picker != nil:
		body = m.picker.view()
	case m.settings != nil:
		m.settings.height = m.view.Height()
		body = m.settingsBody()
	case m.showSplash():
		body = m.splash(m.width, m.view.Height())
		// The splash is not cut to its slot (a note matters more than the height), but a dialog
		// leaves it three rows, and the status bar must stay on the screen.
		if rows := strings.Split(body, "\n"); len(m.dialogs) > 0 && len(rows) > m.view.Height() {
			body = strings.Join(rows[:max(m.view.Height(), 0)], "\n")
		}
	}
	// One-line parts are clipped to the width: a line the terminal wraps would push the frame out
	// of the window.
	clip := lipgloss.NewStyle().MaxWidth(max(m.width, 1))
	v := tea.NewView(strings.Join([]string{
		clip.Render(m.header()),
		body,
		m.bottom(),
		clip.Render(statusBar(label, color, status, hints, m.width)),
		clip.Render(m.footer()),
	}, "\n"))
	// The alternate screen keeps the TUI inside the window: there is no terminal scrollback to
	// scroll into, and the wheel arrives as MouseWheelMsg for the transcript instead. Selecting
	// text then takes shift+drag in most terminals.
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.mouseOff {
		v.MouseMode = tea.MouseModeNone
	}
	return v
}

func (m *tuiModel) pill() (string, color.Color) {
	switch {
	case len(m.dialogs) > 0:
		return "APPROVE?", colTool
	case m.running && m.phase != "":
		return m.phase, colTool
	case m.running:
		return "WORKING", colTool
	case m.state == stateAborted:
		return "ABORTED", colErr
	case m.state == stateError:
		return "ERROR", colErr
	}
	return "READY", colOK
}

// cwd is the working directory, for relative paths in a paste.
func (m *tuiModel) cwd() string {
	if m.env != nil {
		return m.env.CWD()
	}
	return "."
}

// header shows the brand, the session name, the model, the permission mode and the working
// directory. The directory comes last and loses its start first, so the rest stays readable in a
// narrow window or a deep directory.
func (m *tuiModel) header() string {
	var parts []string
	if name := m.rt.SessionName(); name != "" {
		parts = append(parts, "“"+name+"”")
	}
	if p := m.agent.Provider(); p != nil {
		info := p.Info()
		if m.rt.HasModel() {
			parts = append(parts, info.Provider+"/"+info.ID)
		} else {
			parts = append(parts, "no model · /model to pick one")
		}
	}
	parts = append(parts, m.permissionLabel())
	brand := " " + tuiBrandStyle.Render("◆ larp")
	room := m.width - lipgloss.Width(brand) - 3
	text := strings.Join(parts, " · ")
	if m.env != nil {
		cwd := m.env.CWD()
		if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(cwd, home) {
			cwd = "~" + strings.TrimPrefix(cwd, home)
		}
		if left := room - lipgloss.Width(text) - 3; left >= 12 {
			text += " · " + truncateLeft(cwd, left)
		}
	}
	return brand + "  " + tuiStatusStyle.Render(truncate(text, room))
}

// truncateLeft shortens s to width runes by dropping its start, marked with "…".
func truncateLeft(s string, width int) string {
	r := []rune(s)
	if width <= 1 || len(r) <= width {
		return s
	}
	return "…" + string(r[len(r)-width+1:])
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}
