package tui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Approval rules (TUI-013): "allow always" can be narrower than the whole tool (a command prefix,
// a directory), can be remembered in settings.json for every session, and /approvals lists the
// rules in force and removes saved ones. Rules are saved in the user's own settings.json only: a
// project's .larp/settings.json can only deny (a repository must not loosen what the user set).

// scope is one way to answer "allow always": its label and the rule (or rules, "; "-joined).
type scope struct{ label, rule string }

// alwaysScopes are the ways to answer "allow always" for req, narrowest first: for bash the exact
// command the permission layer proposed, the command's first words ("go test"), every command;
// for write and edit the file's directory, then every call. Most other tools have one.
func alwaysScopes(req contract.ApprovalRequest, cwd string) []scope {
	if req.Rule == "" {
		return nil
	}
	out := []scope{{label: "this exactly: " + req.Rule, rule: req.Rule}}
	switch req.ToolName {
	case "bash", "bg_start":
		var prefixes []string
		narrower := false
		for _, r := range strings.Split(req.Rule, "; ") {
			words := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(r, "bash("), ")"))
			p := commandPrefix(words)
			narrower = narrower || len(p) < len(words)
			prefixes = append(prefixes, "bash("+strings.Join(p, " ")+")")
		}
		if narrower && strings.HasPrefix(req.Rule, "bash(") {
			rule := strings.Join(prefixes, "; ")
			out = append(out, scope{label: "commands starting with " + strings.TrimSuffix(strings.TrimPrefix(rule, "bash("), ")") + " …", rule: rule})
		}
		out = append(out, scope{label: "every shell command (bash)", rule: "bash"})
	case "edit", "write":
		var a struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(req.Args, &a) != nil || a.Path == "" {
			return out
		}
		abs := a.Path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(cwd, abs)
		}
		dir := filepath.Dir(filepath.Clean(abs))
		verb := map[string]string{"edit": "edits", "write": "writes"}[req.ToolName]
		out = []scope{
			{label: fmt.Sprintf("%s in %s", verb, shortHome(dir)), rule: req.ToolName + "(" + dir + ")"},
			{label: "every " + req.ToolName + " (" + req.ToolName + ")", rule: req.ToolName},
		}
		if req.Rule != req.ToolName {
			out = append([]scope{{label: "this exactly: " + req.Rule, rule: req.Rule}}, out...)
		}
	}
	// Drop duplicates (a one-word command's prefix is the command).
	var uniq []scope
	for _, s := range out {
		if !containsRule(uniq, s.rule) {
			uniq = append(uniq, s)
		}
	}
	return uniq
}

func containsRule(ss []scope, rule string) bool {
	for _, s := range ss {
		if s.rule == rule {
			return true
		}
	}
	return false
}

// commandPrefix is the words a command's rule is widened to: the program and, when the next word
// is a subcommand rather than a flag, a path or a value, that word too ("go test", "npm run").
func commandPrefix(words []string) []string {
	if len(words) <= 1 {
		return words
	}
	if w := words[1]; !strings.HasPrefix(w, "-") && !strings.ContainsAny(w, "/.=:$\"'") {
		return words[:2]
	}
	return words[:1]
}

// chooseScope opens the scope chooser of the dialog on screen.
func (m *tuiModel) chooseScope(d *approvalDialog) {
	d.scopes = alwaysScopes(d.req, m.cwd())
	d.choosing, d.scopeSel, d.save = true, 0, false
	m.layout()
}

// scopeKey handles keys while the scope chooser is open.
func (m *tuiModel) scopeKey(d *approvalDialog, key string) {
	switch key {
	case "up", "k", "shift+tab":
		d.scopeSel = (d.scopeSel - 1 + len(d.scopes)) % len(d.scopes)
	case "down", "j", "tab":
		d.scopeSel = (d.scopeSel + 1) % len(d.scopes)
	case "s", " ":
		d.save = !d.save
	case "esc":
		d.choosing = false
		m.layout()
	case "enter":
		rule := d.scopes[d.scopeSel].rule
		save := d.save
		m.answerApproval(contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: rule})
		if save {
			var saved []string
			for _, r := range strings.Split(rule, "; ") {
				if err := m.rt.AddAllowRule(r); err != nil {
					m.fail("could not save the rule " + r + ": " + err.Error())
					return
				}
				saved = append(saved, r)
			}
			m.appendInfo("Saved to settings.json for every session: " + strings.Join(saved, ", ") + ". /approvals lists and removes rules.")
			m.refresh()
		}
	}
}

// scopeView renders the scope chooser inside the dialog.
func scopeView(d *approvalDialog) []string {
	out := []string{tuiToolName.Render("Always allow:")}
	for i, s := range d.scopes {
		mark := "( ) "
		if i == d.scopeSel {
			mark = tuiBrandStyle.Render("(•) ")
		}
		out = append(out, "  "+mark+s.label)
	}
	box := "[ ]"
	if d.save {
		box = tuiOkStyle.Render("[x]")
	}
	out = append(out, "  "+box+" remember it in settings.json for every session",
		keyHints("↑↓", "choose", "s", "remember", "enter", "allow", "esc", "back"))
	return out
}

// ---- /approvals ----

func (m *tuiModel) cmdApprovals(args string) tea.Cmd {
	if args != "" {
		return m.cmdPermissions(args) // "/approvals auto": the old name of /permissions
	}
	saved, grants := m.rt.AllowRules(), m.rt.SessionGrants()
	if len(saved)+len(grants) == 0 {
		m.fail("no always-allow rules yet: answer a question with \"allow always\" (a), or add permissions.allow to settings.json")
		return nil
	}
	var items []pickItem
	for _, r := range saved {
		items = append(items, pickItem{value: "saved:" + r, label: r, detail: "settings.json · every session · enter removes", ready: true})
	}
	for _, r := range grants {
		if !containsString(saved, r) {
			items = append(items, pickItem{value: "session:" + r, label: r, detail: "this session only", ready: false})
		}
	}
	m.picker = newPicker(pickRule, "Always-allow rules (enter on a saved one removes it)", items, m.width, m.view.Height())
	m.layout()
	return nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// chooseRule handles enter on a rule in /approvals.
func (m *tuiModel) chooseRule(value string) {
	kind, rule, _ := strings.Cut(value, ":")
	if kind != "saved" {
		m.status = rule + " lasts for this session; /new starts without it"
		return
	}
	m.confirm = &confirm{
		question: fmt.Sprintf("Remove %s from settings.json?", rule),
		yes: func() {
			removed, err := m.rt.RemoveAllowRule(rule)
			switch {
			case err != nil:
				m.fail(err.Error())
			case removed:
				m.appendInfo("Removed " + rule + " from settings.json; it no longer applies.")
				m.refresh()
			}
		},
	}
	m.layout()
}
