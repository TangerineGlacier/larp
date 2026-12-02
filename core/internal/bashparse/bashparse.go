// Package bashparse says what a bash command does, not just what it says: the simple
// commands it runs (through pipes, lists, subshells, command substitutions, and wrappers such
// as sudo and env), the files it redirects to, the directory each command runs in, and which
// of the paths it touches are inside the working directory.
//
// Permission rules and the auto-mode classifier use it (CORE-101, CORE-102). It is a parser
// and a table of facts about common commands, not a shell: it never runs anything, and where
// it cannot tell what will happen (a command that does not parse, eval, a computed command
// name, a script read from a pipe) it says so with Opaque, which every later rule must treat
// as the riskiest case.
//
// Paths are resolved lexically against the working directory, tracking `cd` in straight-line
// code. Symbolic links are not followed, and a path with an expansion in it is Unknown.
package bashparse

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Analysis is what Analyze found in one command string.
type Analysis struct {
	// Source is the command as given.
	Source string
	// Commands are the simple commands in source order, including those inside subshells,
	// command and process substitutions, `sh -c` strings and `find -exec`.
	Commands []Command
	// Redirects are the redirections that belong to no simple command: `> file` on its own,
	// or on a subshell or a block.
	Redirects []Redirect
	// Operators are the control operators and groupings the command uses, each once, in
	// order of first appearance: "|", "|&", "&&", "||", ";", "&", "(", "$(", "<(", ">(".
	Operators []string
	// Opaque is true when part of the command cannot be analysed: it does not parse, or a
	// command is Opaque. Reasons says why.
	Opaque  bool
	Reasons []string
}

// Compound reports whether the command is more than one simple command (a list, a pipeline,
// a substitution), so that a rule for "the command" must hold for every part.
func (a *Analysis) Compound() bool { return len(a.Commands) > 1 }

// Writes returns every path the command redirects output to.
func (a *Analysis) Writes() []PathRef {
	var out []PathRef
	add := func(rs []Redirect) {
		for _, r := range rs {
			if r.Writes && r.Path != nil {
				out = append(out, *r.Path)
			}
		}
	}
	add(a.Redirects)
	for i := range a.Commands {
		add(a.Commands[i].Redirects)
	}
	return out
}

// Command is one simple command, as it will run: wrappers such as sudo and env are removed
// from Name and Args and listed in Wrappers.
type Command struct {
	// Name is the program or builtin, "" when it cannot be known (see Opaque).
	Name string
	// Args are the arguments after Name.
	Args []Arg
	// Env are the assignments in front of the command (`FOO=1 make`).
	Env []Assign
	// Wrappers are the commands that run Name, outermost first: sudo, env, nohup, time, xargs.
	Wrappers []string
	// Sudo is true when sudo or doas runs the command.
	Sudo bool
	// Redirects are the redirections of this command.
	Redirects []Redirect
	// Paths are the arguments that name files, in order: every operand of a command that
	// works on files (rm, cp, cat, ...), and any other argument that looks like a path.
	Paths []PathRef
	// Dir is the directory the command runs in, after any earlier `cd`; "" when it is not
	// known. It is the working directory when there was no cd.
	Dir string
	// Via says where the command sits when it does not run at the top level: "subshell",
	// "substitution", "process substitution", "sh -c", "eval", "find -exec".
	Via string
	// InPipe is true when the command is one side of a pipe.
	InPipe bool
	// Background is true when the command ends with `&`.
	Background bool
	// Opaque is true when what the command does cannot be known from its text: eval and
	// source, a shell given a string or a file or its input to run, a computed command name,
	// su, and options of a wrapper this package does not know. Reason says why.
	Opaque bool
	Reason string
}

// Program is the name of the program without its directory: "rm" for "/bin/rm".
func (c Command) Program() string { return filepath.Base(c.Name) }

// Arg is one word of a command, after quote removal.
type Arg struct {
	// Text is the word's value. When Dynamic it is the source text of the word, not a value.
	Text string
	// Dynamic is true when the word contains an expansion (a variable other than $HOME, a
	// command substitution, arithmetic): its value is not known.
	Dynamic bool
	// Glob is true when the word has an unquoted *, ? or [ in it.
	Glob bool
}

// Assign is `NAME=value` in front of a command.
type Assign struct {
	Name  string
	Value Arg
}

// Redirect is one redirection.
type Redirect struct {
	// Op is the operator as written: ">", ">>", "<", "<>", ">&", "<&", ">|", "&>", "&>>",
	// "<<", "<<-" or "<<<".
	Op string
	// Fd is the file descriptor written before the operator, "" when there is none.
	Fd string
	// Target is the word after the operator; empty for a here-document.
	Target Arg
	// Path is the file the redirection opens, nil for a descriptor duplication (`2>&1`), a
	// here-document or a here-string.
	Path *PathRef
	// Writes is true when the redirection can create or change the file.
	Writes bool
}

// PathRef is a path a command names.
type PathRef struct {
	// Raw is the path as written, after quote removal.
	Raw string
	// Abs is the cleaned absolute path, "" when Unknown.
	Abs string
	// Inside is true when Abs is the working directory or below it. It is false for
	// anything Unknown, so a rule that allows only inside paths allows none of those.
	Inside bool
	// Unknown is true when the path has an expansion in it, or follows a `cd` whose target is
	// not known, so it cannot be resolved.
	Unknown bool
}

// Option configures Analyze.
type Option func(*analyzer)

// WithCWD sets the working directory the command runs in. Without it paths are not resolved:
// relative ones are Unknown.
func WithCWD(dir string) Option { return func(a *analyzer) { a.cwd = dir } }

// WithHome sets the home directory that `~` and $HOME stand for. The default is the
// current user's home directory; when that is not known `~` is Unknown.
func WithHome(dir string) Option { return func(a *analyzer) { a.home = dir; a.homeSet = true } }

// Analyze parses cmd and describes what it runs. It never fails: a command that does not
// parse is returned Opaque.
func Analyze(cmd string, opts ...Option) Analysis {
	a := &analyzer{src: cmd}
	for _, o := range opts {
		o(a)
	}
	if !a.homeSet {
		a.home, _ = os.UserHomeDir()
	}
	if a.cwd != "" {
		a.cwd = filepath.Clean(a.cwd)
	}
	a.dir = a.cwd
	a.res.Source = cmd

	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		a.opaque("does not parse: " + err.Error())
		return a.res
	}
	a.walk(f)
	return a.res
}

type analyzer struct {
	src     string
	cwd     string
	home    string
	homeSet bool

	res    Analysis
	dir    string // the directory commands run in now; "" once a cd made it unknown
	depth  int    // nesting of sh -c / find -exec re-analysis
	via    string // set while analysing a nested string
	stack  []frame
	inPipe map[*syntax.Stmt]bool
	// pending holds what was found in nested strings (sh -c) until the command that held them
	// has been added, so that source order is kept.
	pending []Analysis
}

// frame is a node Walk is inside of, with the directory to restore when it ends.
type frame struct {
	node syntax.Node
	dir  string
	kind string // "subshell", "substitution", ...; "" for other nodes
}

func (a *analyzer) opaque(reason string) {
	a.res.Opaque = true
	if !slices.Contains(a.res.Reasons, reason) {
		a.res.Reasons = append(a.res.Reasons, reason)
	}
}

func (a *analyzer) operator(op string) {
	if !slices.Contains(a.res.Operators, op) {
		a.res.Operators = append(a.res.Operators, op)
	}
}

// walk visits the tree, keeping the directory and the nesting.
func (a *analyzer) walk(root syntax.Node) {
	syntax.Walk(root, func(n syntax.Node) bool {
		if n == nil { // leaving the node on top of the stack
			top := a.stack[len(a.stack)-1]
			a.stack = a.stack[:len(a.stack)-1]
			if top.kind != "" {
				a.dir = top.dir // a subshell or a substitution cannot cd the shell around it
			}
			return true
		}
		fr := frame{node: n, dir: a.dir}
		switch n := n.(type) {
		case *syntax.Subshell:
			fr.kind = "subshell"
			a.operator("(")
		case *syntax.CmdSubst:
			fr.kind = "substitution"
			a.operator("$(")
		case *syntax.ProcSubst:
			fr.kind = "process substitution"
			if n.Op == syntax.CmdOut {
				a.operator(">(")
			} else {
				a.operator("<(")
			}
		case *syntax.BinaryCmd:
			a.operator(n.Op.String())
			if n.Op == syntax.Pipe || n.Op == syntax.PipeAll {
				if a.inPipe == nil {
					a.inPipe = map[*syntax.Stmt]bool{}
				}
				a.inPipe[n.X], a.inPipe[n.Y] = true, true
			}
		case *syntax.Stmt:
			if n.Semicolon.IsValid() && !n.Background && a.src[n.Semicolon.Offset()] == ';' {
				a.operator(";")
			}
			if n.Background {
				a.operator("&")
			}
			a.stmt(n)
		}
		a.stack = append(a.stack, fr)
		return true
	})
}

// nesting is the innermost enclosing grouping, "" at the top level.
func (a *analyzer) nesting() string {
	for i := len(a.stack) - 1; i >= 0; i-- {
		if k := a.stack[i].kind; k != "" {
			return k
		}
	}
	return ""
}

func (a *analyzer) stmt(s *syntax.Stmt) {
	if d, ok := s.Cmd.(*syntax.DeclClause); ok && a.declClause(s, d) {
		return
	}
	call, ok := s.Cmd.(*syntax.CallExpr)
	if !ok {
		// A subshell, block, loop or `> file` on its own: its redirections belong to the whole.
		for _, r := range s.Redirs {
			a.res.Redirects = append(a.res.Redirects, a.redirect(r))
		}
		return
	}
	if len(call.Args) == 0 {
		// `FOO=bar` alone changes the shell's variables, which later words may expand; not a command.
		for _, r := range s.Redirs {
			a.res.Redirects = append(a.res.Redirects, a.redirect(r))
		}
		return
	}
	c := Command{Dir: a.dir, Via: a.joinVia(a.nesting()), InPipe: a.inPipe[s], Background: s.Background}
	for _, as := range call.Assigns {
		if as.Name != nil && as.Value != nil {
			c.Env = append(c.Env, Assign{Name: as.Name.Value, Value: a.word(as.Value)})
		}
	}
	args := make([]Arg, len(call.Args))
	for i, w := range call.Args {
		args[i] = a.word(w)
	}
	for _, r := range s.Redirs {
		c.Redirects = append(c.Redirects, a.redirect(r))
	}
	a.command(&c, args)
}

// declClause records `export`, `declare` and `typeset` as commands when they list variables
// (`export -p`, `declare -p`, `declare -x`, a bare `export`): that prints the environment, which the
// permission layer must see. One that sets a variable (`export FOO=1`, `declare -r X=1`) or marks a
// name is not a command, like `FOO=bar` alone. It reports whether it recorded the command.
func (a *analyzer) declClause(s *syntax.Stmt, d *syntax.DeclClause) bool {
	if d.Variant == nil || (d.Variant.Value != "export" && d.Variant.Value != "declare" && d.Variant.Value != "typeset" && d.Variant.Value != "readonly") {
		return false
	}
	args := []Arg{{Text: d.Variant.Value}}
	for _, as := range d.Args {
		switch {
		case !as.Naked: // NAME=value sets a variable
			return false
		case as.Name != nil:
			args = append(args, Arg{Text: as.Name.Value})
		case as.Value != nil:
			args = append(args, a.word(as.Value))
		}
	}
	listsAll := len(args) == 1
	listsSome := slices.ContainsFunc(args[1:], func(w Arg) bool {
		return !w.Dynamic && strings.HasPrefix(w.Text, "-") && strings.ContainsAny(w.Text, "px")
	})
	if !listsAll && !listsSome {
		return false
	}
	c := Command{Dir: a.dir, Via: a.joinVia(a.nesting()), InPipe: a.inPipe[s], Background: s.Background}
	for _, r := range s.Redirs {
		c.Redirects = append(c.Redirects, a.redirect(r))
	}
	a.command(&c, args)
	return true
}

// joinVia adds the nested-string context (sh -c, find -exec) to a grouping.
func (a *analyzer) joinVia(group string) string {
	switch {
	case a.via == "":
		return group
	case group == "":
		return a.via
	}
	return a.via + ", " + group
}

// command resolves wrappers, records the command and updates the directory for cd.
func (a *analyzer) command(c *Command, args []Arg) {
	args = a.unwrap(c, args)
	if len(args) == 0 {
		// A wrapper with nothing to run (`sudo`, `env` alone): nothing runs.
		if c.Opaque {
			a.add(c)
		}
		return
	}
	name := args[0]
	c.Args = args[1:]
	if name.Dynamic {
		c.Opaque, c.Reason = true, "the command name is computed"
		a.add(c)
		return
	}
	c.Name = name.Text
	base := filepath.Base(c.Name)
	switch {
	case c.Name == "eval":
		c.Opaque, c.Reason = true, "eval runs a string built at run time"
	case c.Name == "source" || c.Name == ".":
		c.Opaque, c.Reason = true, c.Name+" runs a file's commands"
	case base == "su":
		c.Opaque, c.Reason = true, "su starts another shell"
	case isShell(base):
		a.shell(c)
	}
	a.paths(c)
	a.add(c)
	switch base {
	case "cd", "pushd", "popd":
		a.cd(c)
	case "find":
		a.findExec(c)
	}
}

func (a *analyzer) add(c *Command) {
	if c.Opaque {
		a.opaque(c.Reason)
	}
	a.res.Commands = append(a.res.Commands, *c)
	a.flush()
}

func isShell(name string) bool {
	switch name {
	case "sh", "bash", "zsh", "dash", "ksh", "ash", "fish", "csh", "tcsh":
		return true
	}
	return false
}

// shell handles `sh -c 'script'`, `sh script.sh` and `curl x | sh`. All are Opaque; a
// literal -c string is also analysed, so its commands can be seen.
func (a *analyzer) shell(c *Command) {
	script, hasC := "", false
	var literal bool
	for i := 0; i < len(c.Args); i++ {
		t := c.Args[i]
		if t.Dynamic || !strings.HasPrefix(t.Text, "-") || t.Text == "-" {
			break
		}
		// -c, possibly combined as -ec or -lc.
		if !strings.HasPrefix(t.Text, "--") && strings.Contains(t.Text, "c") {
			hasC = true
			if i+1 < len(c.Args) {
				script, literal = c.Args[i+1].Text, !c.Args[i+1].Dynamic
			}
			break
		}
	}
	switch {
	case hasC && literal:
		c.Opaque, c.Reason = true, c.Name+" -c runs a string of commands"
		a.nested(c, script, "sh -c")
	case hasC:
		c.Opaque, c.Reason = true, c.Name+" -c runs a string built at run time"
	case c.InPipe || !slices.ContainsFunc(c.Args, func(t Arg) bool { return !strings.HasPrefix(t.Text, "-") || t.Dynamic }):
		c.Opaque, c.Reason = true, c.Name+" runs a script from its input"
	default:
		c.Opaque, c.Reason = true, c.Name+" runs a script file"
	}
}

// nested analyses a command string found inside a command and adds its commands after c.
func (a *analyzer) nested(c *Command, script, via string) {
	if a.depth >= 4 {
		a.opaque("commands nested too deeply to analyse")
		return
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		a.opaque(via + " string does not parse: " + err.Error())
		return
	}
	if c.Via != "" { // the string runs wherever the command does: in a subshell, a substitution
		via += ", " + c.Via
	}
	inner := &analyzer{src: script, cwd: a.cwd, home: a.home, homeSet: true, dir: c.Dir, depth: a.depth + 1, via: via}
	inner.walk(f)
	// The commands go after c, which has not been added yet: queue them.
	a.pending = append(a.pending, inner.res)
}
