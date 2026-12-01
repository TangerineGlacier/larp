package permission

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// flagSet is the options of a command: single letters ("r", "f") from clusters like -rf, and
// long names ("force") from --force or --force=x. Arguments after "--" are not options.
type flagSet struct {
	short map[rune]bool
	long  map[string]bool
}

func flagsOf(c bashparse.Command) flagSet {
	f := flagSet{short: map[rune]bool{}, long: map[string]bool{}}
	for _, a := range c.Args {
		if a.Dynamic {
			continue
		}
		switch {
		case a.Text == "--":
			return f
		case strings.HasPrefix(a.Text, "--"):
			name, _, _ := strings.Cut(a.Text[2:], "=")
			f.long[name] = true
		case strings.HasPrefix(a.Text, "-") && len(a.Text) > 1:
			for _, r := range a.Text[1:] {
				f.short[r] = true
			}
		}
	}
	return f
}

func (f flagSet) any(short string, long ...string) bool {
	for _, r := range short {
		if f.short[r] {
			return true
		}
	}
	for _, l := range long {
		if f.long[l] {
			return true
		}
	}
	return false
}

// words are a simple command as rules see it: the program (without its directory) and then the
// arguments, as written.
func words(c bashparse.Command) []string {
	w := make([]string, 0, len(c.Args)+1)
	w = append(w, c.Program())
	for _, a := range c.Args {
		w = append(w, a.Text)
	}
	return w
}

// pathScope is where a path stands relative to the places a command must not wipe.
type pathScope struct{ cwd, home string }

// ancestorOrSelf reports whether dir is path, or a directory above it.
func ancestorOrSelf(dir, path string) bool {
	if dir == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// catastrophic reports whether a recursive operation on p would take away something that must
// not go: a filesystem root, the home directory or a directory above it, the working directory
// or one above it, or everything in one of those (`/*`, `~/*`, `*`).
func (s pathScope) catastrophic(p bashparse.PathRef) (why string, bad bool) {
	if p.Unknown || p.Abs == "" {
		return "", false // an unknown target is asked about, not refused
	}
	abs := p.Abs
	whole := false
	if filepath.Base(abs) == "*" { // all the contents of the directory
		abs, whole = bashparse.DirPath(abs), true
	}
	switch {
	case abs == bashparse.DirPath(abs):
		return "the filesystem root", true
	case ancestorOrSelf(abs, s.home) && s.home != "":
		if abs == s.home {
			return "the home directory", true
		}
		return "a directory that contains the home directory", true
	case ancestorOrSelf(abs, s.cwd):
		if whole || abs == s.cwd {
			return "the working directory", true
		}
		return "a directory that contains the working directory", true
	}
	return "", false
}

var forkBomb = regexp.MustCompile(`:\s*\(\s*\)\s*\{[^}]*:\s*\|\s*:[^}]*&`)

// blockDevice matches device files whose contents are whole disks.
var blockDevice = regexp.MustCompile(`^/dev/(sd|hd|vd|xvd|nvme|mmcblk|disk|rdisk|loop|dm-)`)

// hardDeny returns why a shell command is refused in every mode, "" when it is not. Each rule
// reads the analysis, not the text, so quoting, wrappers, sudo and an earlier cd change nothing.
func hardDeny(a *bashparse.Analysis, scope pathScope) string {
	if forkBomb.MatchString(a.Source) {
		return "a fork bomb"
	}
	for _, c := range a.Commands {
		if why := denyCommand(c, scope); why != "" {
			return why
		}
	}
	for _, r := range allRedirects(a) {
		if r.Writes && r.Path != nil && !r.Path.Unknown && blockDevice.MatchString(r.Path.Abs) {
			return "writing straight to the disk device " + r.Path.Abs
		}
	}
	return ""
}

func allRedirects(a *bashparse.Analysis) []bashparse.Redirect {
	out := slices.Clone(a.Redirects)
	for _, c := range a.Commands {
		out = append(out, c.Redirects...)
	}
	return out
}

func denyCommand(c bashparse.Command, scope pathScope) string {
	prog := c.Program()
	f := flagsOf(c)
	switch {
	case prog == "rm" && f.any("rR", "recursive"):
		for _, p := range c.Paths {
			if what, bad := scope.catastrophic(p); bad {
				return "recursive removal of " + what + " (" + p.Raw + ")"
			}
		}
	case (prog == "chmod" || prog == "chown" || prog == "chgrp") && f.any("R", "recursive"):
		for _, p := range c.Paths {
			if what, bad := scope.catastrophic(p); bad {
				return "changing permissions or ownership of " + what + " (" + p.Raw + ") recursively"
			}
		}
	case prog == "git":
		return denyGit(c, f)
	case strings.HasPrefix(prog, "mkfs"):
		return "formatting a disk (" + prog + ")"
	case prog == "dd":
		for _, p := range c.Paths {
			if !p.Unknown && blockDevice.MatchString(p.Abs) && slices.ContainsFunc(c.Args, func(a bashparse.Arg) bool {
				return strings.HasPrefix(a.Text, "of=") && strings.TrimPrefix(a.Text, "of=") == p.Raw
			}) {
				return "writing straight to the disk device " + p.Abs
			}
		}
	case slices.Contains([]string{"shutdown", "reboot", "halt", "poweroff"}, prog):
		return "shutting down or rebooting the machine"
	case prog == "init" && len(c.Args) == 1 && (c.Args[0].Text == "0" || c.Args[0].Text == "6"):
		return "shutting down or rebooting the machine"
	case prog == "systemctl" && slices.ContainsFunc(c.Args, func(a bashparse.Arg) bool {
		return slices.Contains([]string{"poweroff", "reboot", "halt", "kexec"}, a.Text)
	}):
		return "shutting down or rebooting the machine"
	}
	return ""
}

// gitSubcommand returns the subcommand of a git command line and the arguments after it,
// skipping git's own options (-C dir, -c key=value, --no-pager, ...).
func gitSubcommand(c bashparse.Command) (string, []bashparse.Arg, bool) {
	args := c.Args
	for i := 0; i < len(args); i++ {
		t := args[i]
		if t.Dynamic {
			return "", nil, false
		}
		switch {
		case t.Text == "-C" || t.Text == "-c" || t.Text == "--git-dir" || t.Text == "--work-tree" || t.Text == "--namespace":
			i++ // the option's value
		case strings.HasPrefix(t.Text, "-"):
		default:
			return t.Text, args[i+1:], true
		}
	}
	return "", nil, false
}

func denyGit(c bashparse.Command, _ flagSet) string {
	sub, rest, ok := gitSubcommand(c)
	if !ok {
		return ""
	}
	f := flagsOf(bashparse.Command{Args: rest})
	switch sub {
	case "push":
		if f.any("f", "force", "force-with-lease", "force-if-includes", "mirror") ||
			slices.ContainsFunc(rest, func(a bashparse.Arg) bool { return !a.Dynamic && strings.HasPrefix(a.Text, "+") }) {
			return "a force push, which can destroy other people's commits"
		}
	case "reset":
		if f.any("", "hard") {
			return "git reset --hard, which throws away uncommitted work"
		}
	case "clean":
		if f.any("f", "force") && !f.any("n", "dry-run") {
			return "git clean -f, which deletes untracked files for good"
		}
	}
	return ""
}

// readOnlyPrograms never change anything, whatever their arguments, except through the options
// handled in readOnly. Programs that print the environment (env, printenv) are left out: their
// output can carry secrets into the conversation.
var readOnlyPrograms = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "pwd": true, "echo": true, "printf": true,
	"which": true, "whereis": true, "type": true, "file": true, "stat": true, "du": true, "df": true, "date": true,
	"whoami": true, "id": true, "uname": true, "hostname": true, "tree": true, "basename": true, "dirname": true,
	"realpath": true, "readlink": true, "sort": true, "uniq": true, "cut": true, "tr": true, "nl": true, "tac": true,
	"diff": true, "cmp": true, "true": true, "false": true, "test": true, "[": true, "grep": true, "egrep": true,
	"fgrep": true, "rg": true, "column": true, "fold": true, "expand": true, "seq": true, "sleep": true,
	"md5sum": true, "sha1sum": true, "sha256sum": true, "shasum": true, "cksum": true, "ps": true, "uptime": true,
	"free": true, "jq": true, "less": true, "more": true, "fd": true,
	"cd": true, "pushd": true, "popd": true, // they move around inside the command; the paths they name are still checked
}

// readOnlyGit are the git subcommands that only read.
var readOnlyGit = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "rev-parse": true, "ls-files": true, "ls-tree": true,
	"blame": true, "describe": true, "shortlog": true, "cat-file": true, "rev-list": true, "grep": true,
	"show-ref": true, "whatchanged": true, "name-rev": true, "merge-base": true, "count-objects": true,
}

// readOnlyGo are the go subcommands that only read.
var readOnlyGo = map[string]bool{"version": true, "env": true, "list": true, "doc": true, "help": true}

// readOnly reports whether a simple command only reads, so that it may run without asking. Every
// path it names must be inside the working directory, or a harmless device.
func readOnly(c bashparse.Command) bool {
	if c.Opaque || c.Sudo || slices.Contains(c.Wrappers, "xargs") || len(c.Env) > 0 {
		return false
	}
	for _, p := range c.Paths {
		if p.Unknown || (!p.Inside && !harmlessDevice(p.Abs)) {
			return false
		}
	}
	prog, f := c.Program(), flagsOf(c)
	switch prog {
	case "git":
		sub, rest, ok := gitSubcommand(c)
		if !ok {
			return false
		}
		if slices.ContainsFunc(rest, func(a bashparse.Arg) bool { return strings.HasPrefix(a.Text, "--output") }) {
			return false // git diff --output=file writes
		}
		// Global options other than -C and --no-pager change what git does (-c, --exec-path).
		for _, a := range c.Args {
			if a.Text == sub {
				break
			}
			if strings.HasPrefix(a.Text, "-") && a.Text != "-C" && a.Text != "--no-pager" && a.Text != "-P" && a.Text != "--no-optional-locks" {
				return false
			}
		}
		switch sub { // these list when given only listing options, and create or delete otherwise
		case "branch":
			return onlyArgs(rest, "-a", "-r", "-v", "-vv", "-l", "--list", "--all", "--remotes", "--verbose", "--show-current")
		case "tag":
			return onlyArgs(rest, "-l", "--list", "-n")
		}
		return readOnlyGit[sub]
	case "go":
		sub, _, ok := firstWord(c)
		return ok && readOnlyGo[sub] && !f.any("w")
	case "find":
		// -delete and the -fprint family write; -exec runs another command, which is checked on its own.
		return !slices.ContainsFunc(c.Args, func(a bashparse.Arg) bool {
			return slices.Contains([]string{"-delete", "-fprint", "-fprint0", "-fprintf", "-fls"}, a.Text)
		})
	case "sort":
		return !f.any("o", "output")
	case "sed":
		return sedPrintsLines(c)
	case "tee", "awk":
		return false
	}
	return readOnlyPrograms[prog]
}

// sedLineRange is the one sed script that reads a slice of a file: print line N, lines N,M, N to the
// end ($) or the last line.
var sedLineRange = regexp.MustCompile(`^(\d+(,(\d+|\$))?|\$)p$`)

// sedPrintsLines reports whether a sed command only prints lines: `sed -n 'N,Mp' file`. Models read
// slices of files that way all the time. Every other sed can write (-i, the w command, s///w) or run
// a command (e), so it is not read-only: the one flag is exactly -n, the script is the first
// word that is not a flag and must be a bare line range, and what follows are files.
func sedPrintsLines(c bashparse.Command) bool {
	quiet, script := false, false
	for _, a := range c.Args {
		switch {
		case a.Dynamic:
			return false
		case !script && a.Text == "-n" && !quiet:
			quiet = true
		case !script && strings.HasPrefix(a.Text, "-"):
			return false // -i, -e, -f, -s, -E, --expression, --in-place, --, ...
		case !script:
			if !quiet || !sedLineRange.MatchString(a.Text) {
				return false
			}
			script = true
		case strings.HasPrefix(a.Text, "-") && a.Text != "-":
			return false // a flag after the script, as GNU sed allows, is not looked at
		}
	}
	return script
}

// onlyArgs reports whether every argument is one of the listed options.
func onlyArgs(args []bashparse.Arg, allowed ...string) bool {
	return !slices.ContainsFunc(args, func(a bashparse.Arg) bool { return a.Dynamic || !slices.Contains(allowed, a.Text) })
}

func firstWord(c bashparse.Command) (string, []bashparse.Arg, bool) {
	for i, a := range c.Args {
		if a.Dynamic {
			return "", nil, false
		}
		if !strings.HasPrefix(a.Text, "-") {
			return a.Text, c.Args[i+1:], true
		}
	}
	return "", nil, false
}

// harmlessDevice is a device file that a command may read or write without harm.
func harmlessDevice(p string) bool {
	switch p {
	case "/dev/null", "/dev/zero", "/dev/stdin", "/dev/stdout", "/dev/stderr", "/dev/tty":
		return true
	}
	return false
}

// escapes reports whether a redirection writes somewhere a rule cannot allow: a file outside the
// working directory, or one that cannot be told.
func escapes(r bashparse.Redirect) bool {
	if !r.Writes {
		return false
	}
	return r.Path == nil || r.Path.Unknown || (!r.Path.Inside && !harmlessDevice(r.Path.Abs))
}
