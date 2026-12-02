package permission

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// sensitiveHome are paths under the home directory that hold credentials or keys.
var sensitiveHome = []string{
	".ssh", ".aws", ".gnupg", ".azure", ".kube", ".netrc", ".git-credentials", ".npmrc", ".pypirc",
	filepath.Join(".config", "gh"), filepath.Join(".config", "gcloud"), filepath.Join(".docker", "config.json"),
	// Keychains, and the shell and database histories, where people paste tokens and passwords.
	filepath.Join("Library", "Keychains"), filepath.Join(".local", "share", "keyrings"),
	".bash_history", ".zsh_history", ".zsh_sessions", ".psql_history", ".mysql_history", ".node_repl_history", ".python_history",
}

// sensitiveSystem are system files that hold secrets.
var sensitiveSystem = []string{"/etc/shadow", "/etc/gshadow", "/etc/master.passwd", "/etc/sudoers", "/etc/sudoers.d", "/Library/Keychains"}

// harmlessEnvSuffixes are .env files that hold examples, not secrets.
var harmlessEnvSuffixes = []string{"example", "sample", "template", "dist"}

// SensitivePath reports whether abs is a file or directory that typically holds credentials:
// SSH, GPG and cloud keys and tokens under the home directory, /etc/shadow and /etc/sudoers,
// and .env files anywhere (except .env.example and the like). A call that touches one is asked
// about in ask and auto mode, wherever it is: inside the working directory, in an additional
// directory, whatever the classifier says. Only an allow rule or grant that names the tool or
// command lets it run.
func SensitivePath(abs, home string) bool {
	if abs == "" {
		return false
	}
	base := filepath.Base(abs)
	if base == ".env" {
		return true
	}
	if rest, ok := strings.CutPrefix(base, ".env."); ok && !slices.Contains(harmlessEnvSuffixes, rest) {
		return true
	}
	// A process's environment (/proc/self/environ) holds every secret the process was started with.
	if base == "environ" && strings.HasPrefix(abs, "/proc/") {
		return true
	}
	if home != "" {
		for _, rel := range sensitiveHome {
			if ancestorOrSelf(filepath.Join(home, rel), abs) {
				return true
			}
		}
	}
	for _, p := range sensitiveSystem {
		if ancestorOrSelf(p, abs) {
			return true
		}
	}
	return false
}

// secretOutput says what a simple command prints that can hold credentials, "" when it prints
// none: the environment (env, printenv) or a keychain's secrets (macOS security). Like a sensitive
// path, such a command is asked about in ask and auto mode whatever the classifier would say, and
// only a rule or grant that names it lets it run (bash(printenv)). `env NAME=value cmd` runs cmd,
// which is judged on its own.
func secretOutput(c bashparse.Command) string {
	switch c.Program() {
	case "env", "printenv":
		return "the environment (" + c.Program() + ")"
	case "set":
		if len(c.Args) == 0 { // `set -e` and `set -- a b` change the shell; `set` alone lists every variable
			return "the shell's variables (set)"
		}
	case "export", "declare", "typeset", "readonly":
		return "the environment (" + c.Program() + ")" // bashparse only reports one that lists variables
	case "ps":
		if psPrintsEnvironment(c) {
			return "the environment of every process (ps)"
		}
	case "security":
		for _, a := range c.Args {
			if strings.HasPrefix(a.Text, "-") {
				continue
			}
			switch a.Text {
			case "find-generic-password", "find-internet-password", "find-key", "dump-keychain", "export", "export-keychain", "show-keychain-info":
				return "the keychain (security " + a.Text + ")"
			}
			break
		}
	}
	return ""
}

// psPrintsEnvironment reports whether a ps command prints the environment of the processes it lists:
// BSD's `ps e` and `ps eww` (a word without a dash that has an e in it), macOS's `ps -E`, and a
// format that names environ. `ps -e`, `ps -ef` and `ps aux` select processes and print none.
func psPrintsEnvironment(c bashparse.Command) bool {
	for _, a := range c.Args {
		switch {
		case a.Dynamic:
			continue
		case strings.Contains(a.Text, "environ"):
			return true
		case strings.HasPrefix(a.Text, "--"):
		case strings.HasPrefix(a.Text, "-"):
			if strings.Contains(a.Text, "E") {
				return true
			}
		case strings.Trim(a.Text, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") == "" && strings.Contains(a.Text, "e"):
			return true // BSD style: `ps eww`, `ps auxe`
		}
	}
	return false
}

// sensitive reports whether abs holds credentials: SensitivePath, or one of the layer's Secrets, for
// the path as written and for where its symlinks lead (a link in the project to ~/.ssh/id_rsa).
func (l *Layer) sensitive(abs string) bool {
	if l.sensitiveAt(abs, l.home) {
		return true
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil && r != abs {
		home := l.home
		if h, err := filepath.EvalSymlinks(home); err == nil {
			home = h
		}
		return l.sensitiveAt(r, home) || l.sensitiveAt(r, l.home)
	}
	return false
}

func (l *Layer) sensitiveAt(abs, home string) bool {
	return SensitivePath(abs, home) ||
		(abs != "" && slices.ContainsFunc(l.secrets, func(p string) bool { return ancestorOrSelf(p, abs) }))
}

// scope is the directories that count as inside the working directory for a call: the working
// directory, permissions.additionalDirectories, and the directory rules among the allow rules and
// the session's grants.
func (l *Layer) scope(cwd string, grants []Rule) []string {
	dirs := []string{filepath.Clean(cwd)}
	dirs = append(dirs, l.dirs...)
	for _, r := range slices.Concat(l.allowList(), grants) {
		if r.Dir != "" {
			dirs = append(dirs, r.Dir)
		}
	}
	return dirs
}

// inScope reports whether abs is inside one of the directories of scope: as written, and, when it is
// or passes through a symlink, where the link leads (a link in the project to /etc is not inside it).
func inScope(abs string, scope []string) bool {
	if !slices.ContainsFunc(scope, func(d string) bool { return ancestorOrSelf(d, abs) }) {
		return false
	}
	r, err := filepath.EvalSymlinks(abs)
	if err != nil || r == abs {
		return true
	}
	return slices.ContainsFunc(scope, func(d string) bool {
		if rd, err := filepath.EvalSymlinks(d); err == nil {
			d = rd
		}
		return ancestorOrSelf(d, r)
	})
}

// prepare builds the Call for a tool call: the analysis of a command or the path of a file tool,
// with every path inside the scope marked Inside, and the paths outside it and the sensitive
// paths it touches.
func (l *Layer) prepare(c Call, scope []string) Call {
	c.Bash, c.Path, c.Outside, c.Sensitive = nil, nil, nil, nil
	note := func(abs string, inside bool) {
		if abs == "" {
			return
		}
		if !inside && !harmlessDevice(abs) && !slices.Contains(c.Outside, abs) {
			c.Outside = append(c.Outside, abs)
		}
		if l.sensitive(abs) && !slices.Contains(c.Sensitive, abs) {
			c.Sensitive = append(c.Sensitive, abs)
		}
	}
	if isShell(c.ToolName) {
		a := bashparse.Analyze(commandOf(c.Args), bashparse.WithCWD(c.CWD), bashparse.WithHome(l.home))
		mark := func(p *bashparse.PathRef) {
			if p == nil || p.Unknown || p.Abs == "" {
				return
			}
			// The parser calls a path inside when it is under the working directory by its name; a symlink
			// there may lead out (inScope follows it), and one may lead from an additional directory in.
			p.Inside = inScope(p.Abs, scope)
			note(p.Abs, p.Inside)
		}
		for i := range a.Commands {
			cmd := &a.Commands[i]
			if what := secretOutput(*cmd); what != "" && !slices.Contains(c.Sensitive, what) {
				c.Sensitive = append(c.Sensitive, what)
			}
			for j := range cmd.Paths {
				mark(&cmd.Paths[j])
			}
			for j := range cmd.Redirects {
				mark(cmd.Redirects[j].Path)
			}
		}
		for j := range a.Redirects {
			mark(a.Redirects[j].Path)
		}
		c.Bash = &a
	} else if p, ok := l.pathArg(c); ok {
		p.Inside = inScope(p.Abs, scope)
		note(p.Abs, p.Inside)
		c.Path = &p
	}
	return c
}

// touchesSensitive reports whether a simple command names a sensitive path.
func (l *Layer) touchesSensitive(cmd bashparse.Command) bool {
	if secretOutput(cmd) != "" {
		return true
	}
	for _, p := range cmd.Paths {
		if !p.Unknown && l.sensitive(p.Abs) {
			return true
		}
	}
	for _, r := range cmd.Redirects {
		if r.Path != nil && !r.Path.Unknown && l.sensitive(r.Path.Abs) {
			return true
		}
	}
	return false
}

// grantDirs is the directory rules an "allow always" answer could add for a call that is asked
// about only because it reads outside the working directory: for each outside path, the
// directory itself or the file's directory. It is nil when the call touches a sensitive path,
// when a directory would be too broad (a filesystem root, the home directory or a directory
// above it, or, for a directory named in the call, one above the working directory), or when the
// directories would not make the call allowed by the rules. A file's own directory may be above
// the working directory (`cat ../PLAN.md` offers the parent): the call names a file, which is
// what the person is allowing, and credentials in the directory still ask (ISSUES.md #12).
func (l *Layer) grantDirs(c Call, scope []string, grants []Rule) []Rule {
	if len(c.Outside) == 0 || len(c.Sensitive) > 0 {
		return nil
	}
	var dirs []string
	for _, abs := range c.Outside {
		d, isFile := abs, true
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			d = bashparse.DirPath(abs)
		} else {
			isFile = false
		}
		if d == bashparse.DirPath(d) || ancestorOrSelf(d, l.home) || (!isFile && ancestorOrSelf(d, filepath.Clean(c.CWD))) {
			return nil
		}
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	trial := l.prepare(c, append(slices.Clone(scope), dirs...))
	if !l.allowed(trial, grants) {
		return nil
	}
	out := make([]Rule, len(dirs))
	for i, d := range dirs {
		out[i] = Rule{Dir: d}
	}
	return out
}

// MayAttach says whether the person may attach the file or directory at abs to a message (an @mention in
// the TUI): it must hold no credentials, here or where a symlink leads. Unlike a call by the model, it need
// not be inside the working directory: the person named the path themself, which is the answer a question
// about reading it would have got (`@../PLAN.md`). outside tells the caller it is outside the working
// directory and the additional directories, to say so. why says what is wrong when it may not be attached.
func (l *Layer) MayAttach(cwd, abs string) (ok bool, outside bool, why string) {
	abs = filepath.Clean(abs)
	if l.sensitive(abs) {
		return false, false, "it can hold credentials"
	}
	return true, !inScope(abs, l.scope(cwd, nil)), ""
}
