package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/background"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/subagent"
)

// Sessions lists the sessions of the working directory, most recently updated first.
func (r *Runtime) Sessions(ctx context.Context) ([]contract.SessionSummary, error) {
	list, err := r.store.List(ctx, contract.ListFilter{CWD: r.env.CWD()})
	// The sessions of subagents are linked from their parent's and are not offered as sessions to
	// continue.
	return slices.DeleteFunc(list, func(s contract.SessionSummary) bool { return subagent.IsChildSession(s.Name) }), err
}

// FindSession returns the ID of the session that ref names: a session ID, else the name a
// session of the working directory was given (/name; the newest one when the name was reused),
// else a prefix of one of its IDs that no other session shares.
func (r *Runtime) FindSession(ctx context.Context, ref string) (string, error) {
	return findSession(ctx, r.store, r.env.CWD(), ref)
}

func findSession(ctx context.Context, store contract.SessionStore, cwd, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("no session given")
	}
	list, err := store.List(ctx, contract.ListFilter{CWD: cwd})
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(s contract.SessionSummary) bool { return subagent.IsChildSession(s.Name) })
	for _, s := range list {
		if s.ID == ref {
			return s.ID, nil
		}
	}
	// A full ID of a session of another directory still opens, as it always has.
	if !strings.ContainsAny(ref, `/\*?[`) {
		if s, err := store.Open(ctx, ref); err == nil {
			return s.Header().ID, nil
		}
	}
	for _, s := range list { // newest first, so a reused name finds its latest session
		if s.Name == ref {
			return s.ID, nil
		}
	}
	for _, s := range list {
		if strings.EqualFold(s.Name, ref) {
			return s.ID, nil
		}
	}
	var matches []string
	for _, s := range list {
		if strings.HasPrefix(s.ID, ref) {
			matches = append(matches, s.ID)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no session %s in this directory (by name or ID)", ref)
	case 1:
		return matches[0], nil
	}
	return "", fmt.Errorf("%q matches %d session IDs; give more of the ID", ref, len(matches))
}

// NewSession starts a new, empty session on the current model.
func (r *Runtime) NewSession(ctx context.Context) error {
	if err := r.idle(); err != nil {
		return err
	}
	s, err := r.store.Create(ctx, contract.CreateOptions{CWD: r.env.CWD()})
	if err != nil {
		return err
	}
	return r.switchTo(ctx, s, false)
}

// ResumeSession opens a stored session by ID and continues it on its own model (or on the current
// one when the session's model cannot be opened, which Notice then says).
func (r *Runtime) ResumeSession(ctx context.Context, id string) error {
	if err := r.idle(); err != nil {
		return err
	}
	if id == r.Session().Header().ID {
		return nil
	}
	s, err := r.store.Open(ctx, id)
	if err != nil {
		return err
	}
	return r.switchTo(ctx, s, true)
}

// ForkPoints returns the user messages on the current branch, oldest first: the points Fork can
// branch from.
func (r *Runtime) ForkPoints() []contract.ForkMessage {
	path, err := r.Session().PathTo("")
	if err != nil {
		return nil
	}
	var out []contract.ForkMessage
	for _, e := range path {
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

// Fork starts a new session holding the conversation before the user message entryID, as pi's
// /fork does, and returns that message's text so the person can edit and resend it. The new
// session records the old one as its parent.
func (r *Runtime) Fork(ctx context.Context, entryID string) (string, error) {
	if err := r.idle(); err != nil {
		return "", err
	}
	cur := r.Session()
	path, err := cur.PathTo(entryID)
	if err != nil {
		return "", err
	}
	me, ok := path[len(path)-1].(*contract.MessageEntry)
	u, isUser := contract.Message(nil), false
	if ok {
		u = me.Message
		_, isUser = u.(*contract.UserMessage)
	}
	if !isUser {
		return "", fmt.Errorf("entry %s is not a user message", entryID)
	}
	text := u.(*contract.UserMessage).Content.Text()
	parent := me.Base().ParentID
	var s contract.Session
	if parent == nil {
		// The first message: the fork is an empty session that names its parent.
		s, err = r.store.Create(ctx, contract.CreateOptions{
			CWD: r.env.CWD(), ParentSession: r.parentRef(ctx, cur), ForkedFromEntryID: entryID,
		})
	} else {
		s, err = r.store.Fork(ctx, cur.Header().ID, *parent)
	}
	if err != nil {
		return "", err
	}
	return text, r.switchTo(ctx, s, parent != nil)
}

// parentRef is how a fork names its parent: a stored session's file path, as pi does, else its ID.
func (r *Runtime) parentRef(ctx context.Context, s contract.Session) string {
	id := s.Header().ID
	if list, err := r.Sessions(ctx); err == nil {
		for _, sum := range list {
			if sum.ID == id && sum.Path != "" {
				return sum.Path
			}
		}
	}
	return id
}

// SessionName returns the current session's name ("" when unnamed).
func (r *Runtime) SessionName() string {
	path, err := r.Session().PathTo("")
	if err != nil {
		return ""
	}
	name := ""
	for _, e := range path {
		if info, ok := e.(*contract.SessionInfoEntry); ok {
			name = info.Name
		}
	}
	return name
}

// SetSessionName names the current session, as pi's /name does; "" clears the name.
func (r *Runtime) SetSessionName(ctx context.Context, name string) error {
	_, err := r.Session().Append(ctx, &contract.SessionInfoEntry{Name: strings.TrimSpace(name)})
	return err
}

// SessionUsage adds up the usage of every assistant message on the current branch, including
// messages compaction has since summarized, and that of the subagents it started.
func (r *Runtime) SessionUsage() contract.Usage {
	var total contract.Usage
	path, err := r.Session().PathTo("")
	if err != nil {
		return total
	}
	for _, e := range path {
		var u *contract.Usage
		if c, ok := subagent.EntryOf(e); ok {
			u = &c.Usage // a subagent's work is part of the session's cost
		} else if me, ok := e.(*contract.MessageEntry); ok {
			if am, ok := me.Message.(*contract.AssistantMessage); ok {
				u = am.Usage
			}
		}
		if u == nil {
			continue
		}
		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		total.CacheReadTokens += u.CacheReadTokens
		total.CacheWriteTokens += u.CacheWriteTokens
		total.TotalTokens += u.TotalTokens
		if u.Cost != nil {
			if total.Cost == nil {
				total.Cost = &contract.Cost{}
			}
			total.Cost.Input += u.Cost.Input
			total.Cost.Output += u.Cost.Output
			total.Cost.CacheRead += u.Cost.CacheRead
			total.Cost.CacheWrite += u.Cost.CacheWrite
			total.Cost.Total += u.Cost.Total
		}
	}
	return total
}

// idle fails with agent.ErrBusy while a run is active.
func (r *Runtime) idle() error {
	if r.Agent().Running() != nil {
		return agent.ErrBusy
	}
	return nil
}

// switchTo replaces the agent with one on s. A new session keeps the current model and thinking
// level; a resumed one uses its own model when it can be opened. The permission and decision layers
// and the permission mode carry over; grants are each session's own (D-089), restored from its
// entries. Event sequence numbers keep increasing.
func (r *Runtime) switchTo(ctx context.Context, s contract.Session, resumed bool) error {
	old := r.Agent()
	opts := r.opts
	opts.Session = s
	opts.Files = execenv.NewTracker()
	reg, err := r.newToolRegistry()
	if err != nil {
		return err
	}
	opts.Tools = reg
	opts.SeqStart = old.LastSeq()
	opts.Provider, opts.Thinking = old.Provider(), old.Thinking()
	opts.Messages = nil

	var a *agent.Agent
	notice := ""
	if resumed {
		own := opts
		if !sessionHasNoModel(s) {
			if _, ref, berr := s.BuildContext(); berr == nil && ref != nil {
				own.Provider, own.Thinking = nil, "" // the session's model and level
			}
		}
		if a, err = agent.FromSession(ctx, s, own); err != nil && own.Provider == nil {
			// The session's model cannot be opened (an unknown provider): stay on the current one.
			if a, err = agent.FromSession(ctx, s, opts); err == nil {
				notice = "This session's model could not be opened; it continues on " + modelRef(opts.Provider.Info()) + "."
			}
		}
	} else {
		a, err = agent.New(opts)
	}
	if err != nil {
		return err
	}
	r.mu.Lock()
	oldSess := r.sess
	r.agent, r.sess = a, s
	r.mu.Unlock()
	r.notice = notice
	old.Close()
	discardIfEmpty(oldSess, r.logger)
	return nil
}

// emptySummary reports whether a stored session holds no conversation: no messages, no name and
// no parent. Such a session is left behind by opening larp (or /new) and leaving without a word.
func emptySummary(s contract.SessionSummary) bool {
	return s.MessageCount == 0 && s.Name == "" && s.ParentSession == ""
}

// discardIfEmpty removes the file of a stored session that holds no conversation (see
// emptySummary), so that /resume and --continue do not offer it. A session with any message, a
// name or a parent is kept.
func discardIfEmpty(s contract.Session, logger *slog.Logger) {
	path := session.Path(s)
	if path == "" || s.Header().ParentSession != "" {
		return
	}
	for _, e := range s.Entries() {
		switch e.(type) {
		case *contract.MessageEntry, *contract.SessionInfoEntry, *contract.CompactionEntry:
			return
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Warn("remove empty session", "path", path, "err", err)
	}
}

func modelRef(m contract.ModelInfo) string { return m.Provider + "/" + m.ID }

// Children returns the subagents this session ran (its larp.subagent entries on the current
// branch), oldest first.
func (r *Runtime) Children() []subagent.Child {
	path, err := r.Session().PathTo("")
	if err != nil {
		return nil
	}
	var out []subagent.Child
	for _, e := range path {
		if c, ok := subagent.EntryOf(e); ok {
			out = append(out, c)
		}
	}
	return out
}

// ChildMessages returns the messages of a subagent's own session, read only: nothing is written
// to it.
func (r *Runtime) ChildMessages(ctx context.Context, id string) (contract.Messages, error) {
	s, err := r.store.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	msgs, _, err := s.BuildContext()
	return msgs, err
}

// Jobs lists the current session's background jobs, oldest first.
func (r *Runtime) Jobs() []background.Job {
	if r.bg == nil {
		return nil
	}
	return r.bg.Jobs()
}

// JobOutput returns the output a background job has kept.
func (r *Runtime) JobOutput(id int) (string, error) {
	if r.bg == nil {
		return "", fmt.Errorf("no background job %d", id)
	}
	return r.bg.Output(id)
}

// KillJob stops a background job.
func (r *Runtime) KillJob(ctx context.Context, id int) error {
	if r.bg == nil {
		return fmt.Errorf("no background job %d", id)
	}
	return r.bg.Kill(ctx, id)
}

// AllowRules returns the allow rules saved in settings.json (permissions.allow), which apply to
// every session.
func (r *Runtime) AllowRules() []string {
	if r.perms == nil {
		return nil
	}
	return r.perms.Allow()
}

// MayAttach says whether a file or directory may be attached to a message with an @mention: no credentials.
// outside says it is outside the working directory and the additional directories (the person named it, so
// it is allowed, and the transcript says so). why says what is wrong when it may not be.
func (r *Runtime) MayAttach(abs string) (ok, outside bool, why string) {
	if r.perms == nil {
		return true, false, ""
	}
	return r.perms.MayAttach(r.env.CWD(), abs)
}

// AddAllowRule saves rule to settings.json's permissions.allow and applies it at once (TUI-013).
// Rules go in the user's own settings only: a project's .larp/settings.json can only deny.
func (r *Runtime) AddAllowRule(rule string) error {
	if _, err := permission.ParseRule(rule); err != nil {
		return err
	}
	rules := r.AllowRules()
	if slices.Contains(rules, rule) {
		return nil
	}
	return r.saveAllow(append(rules, rule))
}

// RemoveAllowRule removes rule from settings.json's permissions.allow, at once. It reports whether
// the rule was there.
func (r *Runtime) RemoveAllowRule(rule string) (bool, error) {
	rules := r.AllowRules()
	i := slices.Index(rules, rule)
	if i < 0 {
		return false, nil
	}
	return true, r.saveAllow(slices.Delete(rules, i, i+1))
}

func (r *Runtime) saveAllow(rules []string) error {
	if r.perms == nil {
		return errors.New("no permission layer")
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		data = nil
	}
	if err := r.SaveSetting([]string{"permissions", "allow"}, data); err != nil {
		return err
	}
	return r.perms.SetAllow(rules)
}

// SessionGrants returns the rules "allow always" answers added to this session (its
// larp.permission_grant entries), oldest first.
func (r *Runtime) SessionGrants() []string {
	path, err := r.Session().PathTo("")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range path {
		ce, ok := e.(*contract.CustomEntry)
		if !ok || ce.CustomType != permission.GrantEntryType {
			continue
		}
		var g struct {
			Rule string `json:"rule"`
		}
		if json.Unmarshal(ce.Data, &g) == nil && g.Rule != "" && !slices.Contains(out, g.Rule) {
			out = append(out, g.Rule)
		}
	}
	return out
}
