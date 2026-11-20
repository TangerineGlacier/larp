package bashparse

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// optSpec says which options a wrapper command takes, so that the command it runs can be found.
type optSpec struct {
	// shortNo and shortVal are single-letter options without and with a value.
	shortNo, shortVal string
	// longNo and longVal are long options without and with a value (`--user root`, `--user=root`).
	longNo, longVal []string
	// shell lists options that start a shell instead of running the command.
	shell []string
	// operand is the number of positional arguments before the command (timeout's duration).
	operand int
}

var wrappers = map[string]optSpec{
	"sudo": {
		shortNo: "EHnSbkKAe", shortVal: "ughpCDRTUrta", shell: []string{"-i", "-s", "--login", "--shell"},
		longNo:  []string{"--preserve-env", "--non-interactive", "--stdin", "--set-home", "--reset-timestamp", "--background", "--askpass"},
		longVal: []string{"--user", "--group", "--host", "--prompt", "--chdir", "--role", "--type", "--other-user", "--close-from"},
	},
	"doas":    {shortNo: "nLs", shortVal: "uC", shell: []string{"-s"}},
	"env":     {shortNo: "i0v", shortVal: "uCa", longNo: []string{"--ignore-environment", "--null", "--debug"}, longVal: []string{"--unset", "--chdir", "--argv0"}, shell: []string{"-S", "--split-string"}},
	"nohup":   {},
	"time":    {shortNo: "pv"},
	"command": {shortNo: "p"},
	"builtin": {},
	"exec":    {shortNo: "cl", shortVal: "a"},
	"nice":    {shortVal: "n", longVal: []string{"--adjustment"}},
	"timeout": {shortNo: "v", shortVal: "sk", longNo: []string{"--foreground", "--preserve-status", "--verbose"}, longVal: []string{"--signal", "--kill-after"}, operand: 1},
	"setsid":  {shortNo: "cfw", longNo: []string{"--ctty", "--fork", "--wait"}},
	"stdbuf":  {shortVal: "ioe", longVal: []string{"--input", "--output", "--error"}},
	"xargs": {
		shortNo: "0rtpxo", shortVal: "nPILdsEa",
		longNo:  []string{"--null", "--no-run-if-empty", "--verbose", "--interactive", "--exit", "--open-tty"},
		longVal: []string{"--max-args", "--max-procs", "--replace", "--max-lines", "--delimiter", "--max-chars", "--eof", "--arg-file"},
	},
}

var assignRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// unwrap removes the wrapper commands in front of the command that runs and records them on c.
// A wrapper with nothing to run (`env`, `sudo`, `timeout 5`) is itself the command: env alone
// prints the environment.
func (a *analyzer) unwrap(c *Command, args []Arg) []Arg {
	for len(args) > 0 && !args[0].Dynamic {
		name := filepath.Base(args[0].Text)
		spec, ok := wrappers[name]
		if !ok {
			break
		}
		orig, rest := args, args[1:]
		// `command -v ls` only looks a command up; it runs nothing.
		if name == "command" && len(rest) > 0 && (rest[0].Text == "-v" || rest[0].Text == "-V") {
			break
		}
		var okOpts, shell bool
		rest, okOpts, shell = skipOpts(rest, spec)
		switch {
		case shell:
			c.Wrappers = append(c.Wrappers, name)
			c.Opaque, c.Reason = true, name+" starts a shell"
			return nil
		case !okOpts:
			c.Wrappers = append(c.Wrappers, name)
			c.Opaque, c.Reason = true, "options of "+name+" that are not understood"
			return nil
		}
		var env []Assign
		if name == "env" { // env NAME=value cmd
			for len(rest) > 0 && !rest[0].Dynamic && assignRE.MatchString(rest[0].Text) {
				k, v, _ := strings.Cut(rest[0].Text, "=")
				env = append(env, Assign{Name: k, Value: Arg{Text: v}})
				rest = rest[1:]
			}
		}
		if len(rest) < spec.operand {
			return orig
		}
		rest = rest[spec.operand:]
		if len(rest) == 0 {
			return orig
		}
		c.Wrappers = append(c.Wrappers, name)
		c.Env = append(c.Env, env...)
		if name == "sudo" || name == "doas" {
			c.Sudo = true
		}
		args = rest
	}
	return args
}

// skipOpts consumes the options at the start of args. ok is false when it meets one it does
// not know; shell is true for an option that starts a shell.
func skipOpts(args []Arg, spec optSpec) (rest []Arg, ok, shell bool) {
	for len(args) > 0 {
		t := args[0]
		if t.Dynamic || !strings.HasPrefix(t.Text, "-") || t.Text == "-" {
			return args, true, false
		}
		args = args[1:]
		if t.Text == "--" {
			return args, true, false
		}
		if slices.Contains(spec.shell, t.Text) {
			return args, true, true
		}
		if strings.HasPrefix(t.Text, "--") {
			name, _, hasValue := strings.Cut(t.Text, "=")
			switch {
			case slices.Contains(spec.longNo, name):
			case slices.Contains(spec.longVal, name):
				if !hasValue {
					if len(args) == 0 {
						return nil, true, false
					}
					args = args[1:]
				}
			default:
				return nil, false, false
			}
			continue
		}
		// A cluster of short options: -n1, -0r, -Eu root.
		cluster := t.Text[1:]
		for i := 0; i < len(cluster); i++ {
			ch := string(cluster[i])
			switch {
			case strings.Contains(spec.shortNo, ch):
			case strings.Contains(spec.shortVal, ch):
				if i == len(cluster)-1 { // the value is the next word
					if len(args) == 0 {
						return nil, true, false
					}
					args = args[1:]
				}
				i = len(cluster) // the rest of the cluster is the value
			default:
				return nil, false, false
			}
		}
	}
	return args, true, false
}

// findExec adds the command that find runs for `-exec`, `-execdir`, `-ok` and `-okdir`.
func (a *analyzer) findExec(c *Command) {
	for i := 0; i < len(c.Args); i++ {
		t := c.Args[i]
		if t.Dynamic || !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, t.Text) {
			continue
		}
		j := i + 1
		for j < len(c.Args) && c.Args[j].Text != ";" && c.Args[j].Text != "+" {
			j++
		}
		if j == i+1 {
			continue
		}
		via := "find -exec"
		if c.Via != "" {
			via += ", " + c.Via
		}
		inner := Command{Dir: c.Dir, Via: via, InPipe: c.InPipe}
		a.command(&inner, slices.Clone(c.Args[i+1:j]))
		i = j
	}
}

// flush adds the commands found in nested strings after the command that held them.
func (a *analyzer) flush() {
	for _, r := range a.pending {
		a.res.Commands = append(a.res.Commands, r.Commands...)
		a.res.Redirects = append(a.res.Redirects, r.Redirects...)
		for _, op := range r.Operators {
			a.operator(op)
		}
		for _, why := range r.Reasons {
			a.opaque(why)
		}
		if r.Opaque && len(r.Reasons) == 0 {
			a.res.Opaque = true
		}
	}
	a.pending = nil
}
