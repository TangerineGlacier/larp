package rpc

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/subagent"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

// runPi handles the commands that read or change the session, the model and the thinking
// level (CORE-067). handled is false for a command it does not know.
func (s *server) runPi(cmd contract.RPCCommand) (data any, handled bool, err error) {
	handled = true
	switch cmd.Type {
	case contract.RPCGetAvailableModels:
		return map[string][]contract.ModelInfo{"models": s.availableModels()}, true, nil
	case contract.RPCCycleModel:
		data, err = s.whenIdle(s.cycleModel)
	case contract.RPCSetThinkingLevel:
		if !contract.ValidThinkingLevel(cmd.Level) {
			return nil, true, errf(contract.RPCErrInvalidParams, "level must be one of off, minimal, low, medium, high, xhigh, max")
		}
		data, err = s.whenIdle(func() (any, error) {
			if _, err := s.current().SetThinking(cmd.Level); err != nil {
				return nil, err
			}
			return nil, nil
		})
	case contract.RPCCycleThinkingLevel:
		data, err = s.whenIdle(s.cycleThinking)
	case contract.RPCGetAvailableThinkingLevels:
		return map[string][]contract.ThinkingLevel{"levels": contract.SupportedThinkingLevels(s.provider().Info())}, true, nil
	case contract.RPCGetSessionStats:
		return s.stats(), true, nil
	case contract.RPCClone:
		data, err = s.whenIdle(s.clone)
	case contract.RPCGetForkMessages:
		return map[string][]contract.ForkMessage{"messages": forkMessages(s.currentSession())}, true, nil
	case contract.RPCGetEntries:
		data, err = s.entries(cmd.Since)
	case contract.RPCGetTree:
		sess := s.currentSession()
		return map[string]any{"tree": sessionTree(sess.Entries()), "leafId": leafID(sess)}, true, nil
	case contract.RPCGetLastAssistantText:
		return map[string]*string{"text": lastAssistantText(s.current().Messages())}, true, nil
	case contract.RPCSetSessionName:
		name := strings.TrimSpace(cmd.Name)
		if name == "" {
			return nil, true, errf(contract.RPCErrInvalidParams, "Session name cannot be empty")
		}
		if _, err := s.currentSession().Append(s.ctx, &contract.SessionInfoEntry{Name: name}); err != nil {
			return nil, true, err
		}
		return nil, true, nil
	case contract.RPCClearQueue:
		steering, followUp := s.current().ClearQueue()
		return contract.ClearedQueue{Steering: steering, FollowUp: followUp}, true, nil
	case contract.RPCSetSteeringMode, contract.RPCSetFollowUpMode:
		if !cmd.Mode.Valid() {
			return nil, true, errf(contract.RPCErrInvalidParams, `mode must be "all" or "one-at-a-time"`)
		}
		s.mu.Lock()
		if cmd.Type == contract.RPCSetSteeringMode {
			s.steeringMode = cmd.Mode
		} else {
			s.followUpMode = cmd.Mode
		}
		s.mu.Unlock()
		s.applySettings(s.current())
		return nil, true, nil
	case contract.RPCSetPermissionMode:
		if s.opts.Permissions == nil {
			return nil, true, errf(contract.RPCErrUnsupported, "this server has no permission layer")
		}
		if err := s.opts.Permissions.SetPermissionMode(cmd.PermissionMode); err != nil {
			return nil, true, errf(contract.RPCErrInvalidParams, "%v", err)
		}
		return map[string]string{"mode": s.opts.Permissions.PermissionMode()}, true, nil
	case contract.RPCSetAutoCompaction, contract.RPCSetAutoRetry:
		if cmd.Enabled == nil {
			return nil, true, errf(contract.RPCErrInvalidParams, "enabled is required")
		}
		enabled := *cmd.Enabled
		s.mu.Lock()
		if cmd.Type == contract.RPCSetAutoCompaction {
			s.autoCompaction = &enabled
		} else {
			s.autoRetry = &enabled
		}
		s.mu.Unlock()
		s.applySettings(s.current())
		return nil, true, nil
	case contract.RPCAbortRetry:
		s.current().AbortRetry()
		return nil, true, nil
	case contract.RPCBash:
		data, err = s.bash(cmd)
	case contract.RPCAbortBash:
		s.abortBash()
		return nil, true, nil
	case contract.RPCGetCommands:
		// Slash commands: skills, as "skill:<name>" (pi's naming); extensions and prompt templates
		// have none yet.
		cmds := []contract.RPCSlashCommand{}
		for _, sk := range s.skills() {
			cmds = append(cmds, contract.RPCSlashCommand{Name: "skill:" + sk.Name, Description: sk.Description, Source: "skill"})
		}
		return map[string][]contract.RPCSlashCommand{"commands": cmds}, true, nil
	default:
		return nil, false, nil
	}
	return data, handled, err
}

// availableModels is Options.Models, or only the current model when none are configured.
func (s *server) availableModels() []contract.ModelInfo {
	if len(s.opts.Models) > 0 {
		return slices.Clone(s.opts.Models)
	}
	return []contract.ModelInfo{s.provider().Info()}
}

// nextIndex is pi's getNextCycleIndex: nothing to cycle to with fewer than two models.
func nextIndex(current, n int) (int, bool) {
	if n <= 1 {
		return 0, false
	}
	if current < 0 {
		return 0, true
	}
	return (current + 1) % n, true
}

// cycleModel switches to the next available model. It answers null when there is none.
func (s *server) cycleModel() (any, error) {
	models := s.availableModels()
	cur := s.provider().Info()
	i, ok := nextIndex(slices.IndexFunc(models, func(m contract.ModelInfo) bool { return m.Provider == cur.Provider && m.ID == cur.ID }), len(models))
	if !ok {
		return nullData, nil
	}
	p, err := contract.OpenProvider(models[i].Provider, models[i].ID)
	if err != nil {
		return nil, errf(contract.RPCErrUnsupported, "Model not found: %s/%s (%v)", models[i].Provider, models[i].ID, err)
	}
	a := s.current()
	if err := a.SetProvider(p); err != nil {
		return nil, err
	}
	level, err := a.SetThinking(a.Thinking()) // clamp to the new model
	if err != nil {
		return nil, err
	}
	return contract.ModelCycleResult{Model: p.Info(), ThinkingLevel: level}, nil
}

// cycleThinking moves to the next level the model supports; null when it does not reason.
func (s *server) cycleThinking() (any, error) {
	a := s.current()
	info := a.Provider().Info()
	if !info.SupportsThinking {
		return nullData, nil
	}
	levels := contract.SupportedThinkingLevels(info)
	level, err := a.SetThinking(levels[(slices.Index(levels, a.Thinking())+1)%len(levels)])
	if err != nil {
		return nil, err
	}
	return map[string]contract.ThinkingLevel{"level": level}, nil
}

// stats is pi's session statistics: every entry counts, whatever compaction did to the context.
func (s *server) stats() contract.SessionStats {
	sess := s.currentSession()
	st := contract.SessionStats{SessionID: sess.Header().ID, SessionFile: session.Path(sess)}
	var total contract.Usage
	add := func(u *contract.Usage) {
		if u == nil {
			return
		}
		total = total.Add(*u)
		if u.Cost != nil {
			st.Cost += u.Cost.Total
		}
	}
	for _, e := range sess.Entries() {
		switch e := e.(type) {
		case *contract.UsageEntry:
			add(&e.Usage)
		case *contract.CompactionEntry:
			add(e.Usage)
		case *contract.CustomEntry:
			if c, ok := subagent.EntryOf(e); ok {
				add(&c.Usage) // a subagent's cost is part of the session's
			}
		case *contract.MessageEntry:
			st.TotalMessages++
			switch m := e.Message.(type) {
			case *contract.UserMessage:
				st.UserMessages++
			case *contract.ToolResultMessage:
				st.ToolResults++
			case *contract.AssistantMessage:
				st.AssistantMessages++
				for _, b := range m.Content {
					if _, ok := b.(*contract.ToolCallBlock); ok {
						st.ToolCalls++
					}
				}
				add(m.Usage)
			}
		}
	}
	st.Tokens.Input, st.Tokens.Output, st.Tokens.CacheRead, st.Tokens.CacheWrite = total.InputTokens, total.OutputTokens, total.CacheReadTokens, total.CacheWriteTokens
	st.Tokens.Total = total.InputTokens + total.OutputTokens + total.CacheReadTokens + total.CacheWriteTokens
	st.Cache = total.CacheStats()
	if st.Cache != nil {
		waste := cache.Waste(sess.Entries(), cache.ReadPrice(s.modelInfo))
		st.CacheWaste = &waste
	}
	if u := s.current().ContextUsage(); u.ContextWindow > 0 {
		st.ContextUsage = &u
	}
	return st
}

// clone copies the whole current branch into a new session and switches to it (pi: fork at the leaf).
func (s *server) clone() (any, error) {
	cur := s.currentSession()
	leaf := cur.LeafID()
	if leaf == "" {
		return nil, errf(contract.RPCErrInvalidParams, "Cannot clone session: no current entry selected")
	}
	forked, err := s.opts.Store.Fork(s.ctx, cur.Header().ID, leaf)
	if err != nil {
		return nil, notFound(err)
	}
	if err := s.switchTo(forked); err != nil {
		return nil, err
	}
	return map[string]any{"cancelled": false, "sessionId": forked.Header().ID}, nil
}

func leafID(sess contract.Session) *string {
	if id := sess.LeafID(); id != "" {
		return &id
	}
	return nil
}

// forkMessages lists the user messages of the whole session, the points fork can start from.
func forkMessages(sess contract.Session) []contract.ForkMessage {
	out := []contract.ForkMessage{}
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok {
			if u, ok := me.Message.(*contract.UserMessage); ok {
				if text := u.Content.Text(); text != "" {
					out = append(out, contract.ForkMessage{EntryID: e.Base().ID, Text: text})
				}
			}
		}
	}
	return out
}

func (s *server) entries(since *string) (any, error) {
	sess := s.currentSession()
	entries := sess.Entries()
	if since != nil {
		i := slices.IndexFunc(entries, func(e contract.SessionEntry) bool { return e.Base().ID == *since })
		if i < 0 {
			return nil, errf(contract.RPCErrNotFound, "Entry not found: %s", *since)
		}
		entries = entries[i+1:]
	}
	if entries == nil {
		entries = []contract.SessionEntry{}
	}
	return map[string]any{"entries": entries, "leafId": leafID(sess)}, nil
}

// sessionTree builds pi's getTree: nodes by parent, children oldest first, labels resolved
// (the latest label entry for a target wins; an empty label clears it).
func sessionTree(entries []contract.SessionEntry) []*contract.SessionTreeNode {
	nodes := make(map[string]*contract.SessionTreeNode, len(entries))
	for _, e := range entries {
		nodes[e.Base().ID] = &contract.SessionTreeNode{Entry: e, Children: []*contract.SessionTreeNode{}}
	}
	for _, e := range entries {
		if l, ok := e.(*contract.LabelEntry); ok {
			if n := nodes[l.TargetID]; n != nil {
				n.Label, n.LabelTimestamp = l.Label, l.Timestamp
				if l.Label == "" {
					n.LabelTimestamp = 0
				}
			}
		}
	}
	roots := []*contract.SessionTreeNode{}
	for _, e := range entries {
		b := e.Base()
		n := nodes[b.ID]
		var parent *contract.SessionTreeNode
		if b.ParentID != nil && *b.ParentID != b.ID {
			parent = nodes[*b.ParentID]
		}
		if parent == nil { // a root, or an orphan
			roots = append(roots, n)
		} else {
			parent.Children = append(parent.Children, n)
		}
	}
	for _, n := range nodes {
		sort.SliceStable(n.Children, func(i, j int) bool {
			return n.Children[i].Entry.Base().Timestamp < n.Children[j].Entry.Base().Timestamp
		})
	}
	return roots
}

// lastAssistantText is the text of the latest assistant message that is not an empty abort,
// or nil when there is none or it has no text.
func lastAssistantText(msgs contract.Messages) *string {
	for i := len(msgs) - 1; i >= 0; i-- {
		m, ok := msgs[i].(*contract.AssistantMessage)
		if !ok || (m.StopReason == contract.StopAborted && len(m.Content) == 0) {
			continue
		}
		var sb strings.Builder
		for _, b := range m.Content {
			if t, ok := b.(*contract.TextBlock); ok {
				sb.WriteString(t.Text)
			}
		}
		text := strings.TrimSpace(sb.String())
		if text == "" {
			return nil
		}
		return &text
	}
	return nil
}

// applySettings gives an agent the settings the client chose, which outlive any one agent.
func (s *server) applySettings(a *agent.Agent) {
	s.mu.Lock()
	steering, followUp, compaction, retry := s.steeringMode, s.followUpMode, s.autoCompaction, s.autoRetry
	s.mu.Unlock()
	a.SetSteeringMode(steering) // an unset (invalid) mode is ignored and the default stays
	a.SetFollowUpMode(followUp)
	if compaction != nil {
		a.SetAutoCompaction(*compaction)
	}
	if retry != nil {
		a.SetAutoRetry(*retry)
	}
}

// bash runs a command the user typed. It answers when the command ends, so other commands
// (abort_bash among them) are handled meanwhile.
func (s *server) bash(cmd contract.RPCCommand) (any, error) {
	if strings.TrimSpace(cmd.Command) == "" {
		return nil, errf(contract.RPCErrInvalidParams, "command is required")
	}
	a := s.current()
	ctx, cancel := context.WithCancel(s.ctx)
	s.bashMu.Lock()
	if s.bashCancels == nil {
		s.bashCancels = map[int]context.CancelFunc{}
	}
	s.bashSeq++
	n := s.bashSeq
	s.bashCancels[n] = cancel
	s.bashWG.Add(1)
	s.bashMu.Unlock()
	go func() {
		defer s.bashWG.Done()
		defer func() {
			s.bashMu.Lock()
			delete(s.bashCancels, n)
			s.bashMu.Unlock()
			cancel()
		}()
		res, err := builtin.RunUserBash(ctx, s.env, cmd.Command)
		if err != nil {
			s.fail(cmd.ID, cmd.Type, contract.RPCErrInternal, err.Error())
			return
		}
		msg := &contract.BashExecutionMessage{
			Command: cmd.Command, Output: res.Output, ExitCode: res.ExitCode, Cancelled: res.Cancelled,
			Truncated: res.Truncated, FullOutputPath: res.FullOutputPath, ExcludeFromContext: cmd.ExcludeFromContext,
		}
		if err := a.AddBash(msg); err != nil {
			s.fail(cmd.ID, cmd.Type, contract.RPCErrInternal, "the command ran but could not be recorded: "+err.Error())
			return
		}
		s.ok(cmd.ID, cmd.Type, res)
	}()
	return responseLater{}, nil
}

// abortBash cancels every running user command.
func (s *server) abortBash() {
	s.bashMu.Lock()
	defer s.bashMu.Unlock()
	for _, cancel := range s.bashCancels {
		cancel()
	}
}

// stopBash cancels running user commands and waits until they have answered.
func (s *server) stopBash() {
	s.abortBash()
	s.bashWG.Wait()
}

// modelInfo finds a model's information for pricing cache misses: the current model's, else the catalog's.
func (s *server) modelInfo(provider, id string) (contract.ModelInfo, bool) {
	if info := s.current().Provider().Info(); info.Provider == provider && info.ID == id {
		return info, true
	}
	return catalog.Lookup(provider, id)
}
