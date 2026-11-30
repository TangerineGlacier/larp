package bashparse

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// word turns a parsed word into its value after quote removal, or its source text when it has
// an expansion in it.
func (a *analyzer) word(w *syntax.Word) Arg {
	var b strings.Builder
	arg := Arg{}
	for i, p := range w.Parts {
		switch p := p.(type) {
		case *syntax.Lit:
			v := unescape(p.Value)
			if i == 0 && strings.HasPrefix(v, "~") {
				v = a.tilde(v, &arg)
			}
			if strings.ContainsAny(v, "*?[") && !strings.Contains(p.Value, `\`) {
				arg.Glob = true
			}
			b.WriteString(v)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				switch q := q.(type) {
				case *syntax.Lit:
					b.WriteString(unescapeDouble(q.Value))
				case *syntax.ParamExp:
					a.param(q, &b, &arg)
				default:
					arg.Dynamic = true
				}
			}
		case *syntax.ParamExp:
			a.param(p, &b, &arg)
		case *syntax.ExtGlob:
			arg.Glob = true
			b.WriteString(p.Pattern.Value)
		default: // command substitution, arithmetic, process substitution, brace expansion
			arg.Dynamic = true
		}
	}
	arg.Text = b.String()
	if arg.Dynamic {
		arg.Text = a.src[w.Pos().Offset():w.End().Offset()]
	}
	return arg
}

// param adds $HOME when the home directory is known; any other parameter is dynamic.
func (a *analyzer) param(p *syntax.ParamExp, b *strings.Builder, arg *Arg) {
	plain := p.Param != nil && p.Flags == nil && !p.Excl && !p.Length && !p.Width && !p.IsSet &&
		p.NestedParam == nil && p.Index == nil && p.Slice == nil && p.Repl == nil && p.Exp == nil
	if plain && p.Param.Value == "HOME" && a.home != "" {
		b.WriteString(a.home)
		return
	}
	arg.Dynamic = true
}

// tilde expands a leading ~ or ~/ to the home directory; ~user is dynamic.
func (a *analyzer) tilde(v string, arg *Arg) string {
	rest := v[1:]
	if rest != "" && rest[0] != '/' {
		arg.Dynamic = true // ~user
		return v
	}
	if a.home == "" {
		arg.Dynamic = true
		return v
	}
	return a.home + rest
}

// unescape removes the backslashes of unquoted text.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			if s[i] == '\n' { // a line continuation
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// unescapeDouble removes the backslashes that mean something inside double quotes.
func unescapeDouble(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
			i++
			if s[i] == '\n' {
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

var digits = regexp.MustCompile(`^[0-9]+-?$|^-$`)

// redirect describes one redirection.
func (a *analyzer) redirect(r *syntax.Redirect) Redirect {
	out := Redirect{Op: r.Op.String()}
	if r.N != nil {
		out.Fd = r.N.Value
	}
	if r.Word == nil { // a here-document: its body is data
		return out
	}
	out.Target = a.word(r.Word)
	switch r.Op {
	case syntax.WordHdoc:
		return out
	case syntax.DplIn, syntax.DplOut:
		if !out.Target.Dynamic && digits.MatchString(out.Target.Text) {
			return out // 2>&1, 0<&3, >&-: a descriptor, not a file
		}
		if r.Op == syntax.DplIn {
			return out
		}
	}
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrInOut, syntax.RdrAll, syntax.RdrAllClob,
		syntax.AppAll, syntax.AppAllClob, syntax.DplOut: // >&file sends stdout and stderr to the file
		out.Writes = true
	case syntax.RdrIn:
	default:
		return out
	}
	p := a.pathOf(out.Target, a.dir)
	out.Path = &p
	return out
}

// pathOf resolves a path against dir.
func (a *analyzer) pathOf(t Arg, dir string) PathRef {
	p := PathRef{Raw: t.Text}
	if t.Dynamic {
		p.Unknown = true
		return p
	}
	raw := t.Text
	var abs string
	switch {
	case strings.HasPrefix(raw, "/") || filepath.IsAbs(raw):
		abs = CleanPath(raw)
	case dir == "":
		p.Unknown = true
		return p
	default:
		abs = filepath.Join(dir, raw)
	}
	if t.Glob && strings.HasPrefix(filepath.Base(raw), ".") && strings.ContainsAny(filepath.Base(raw), "*?[") {
		p.Unknown = true // .* can match .., which leaves the directory
		return p
	}
	p.Abs = abs
	p.Inside = a.inside(abs)
	return p
}

func (a *analyzer) inside(abs string) bool {
	if a.cwd == "" {
		return false
	}
	rel, err := filepath.Rel(a.cwd, abs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// fileCommands are commands whose operands are files, so every non-option argument is a path.
var fileCommands = map[string]bool{
	"rm": true, "rmdir": true, "cp": true, "mv": true, "ln": true, "install": true, "cat": true, "head": true,
	"tail": true, "less": true, "more": true, "tac": true, "nl": true, "ls": true, "dir": true, "stat": true,
	"file": true, "touch": true, "mkdir": true, "mkfifo": true, "chmod": true, "chown": true, "chgrp": true,
	"truncate": true, "shred": true, "tee": true, "wc": true, "du": true, "readlink": true, "realpath": true,
	"cd": true, "pushd": true, "diff": true, "cmp": true, "sort": true, "uniq": true,
}

func looksLikePath(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, ".") || strings.Contains(s, "/")
}

// paths lists the arguments of c that name files.
func (a *analyzer) paths(c *Command) {
	base := filepath.Base(c.Name)
	isFile := fileCommands[base]
	operands := true // false after the first expression argument of find
	endOpts := false
	for _, arg := range c.Args {
		text := arg.Text
		if base == "find" && !endOpts && !arg.Dynamic && (strings.HasPrefix(text, "-") || text == "(" || text == "!") {
			operands = false
		}
		isFindOperand := base == "find" && operands
		switch {
		case !arg.Dynamic && text == "--":
			endOpts = true
		case !arg.Dynamic && !endOpts && strings.HasPrefix(text, "-") && text != "-":
			// An option; --output=/path names a file too.
			if i := strings.IndexByte(text, '='); strings.HasPrefix(text, "--") && i > 0 && looksLikePath(text[i+1:]) {
				c.Paths = append(c.Paths, a.pathOf(Arg{Text: text[i+1:], Glob: arg.Glob}, c.Dir))
			}
		case base == "dd" && !arg.Dynamic && (strings.HasPrefix(text, "if=") || strings.HasPrefix(text, "of=")):
			c.Paths = append(c.Paths, a.pathOf(Arg{Text: text[3:], Glob: arg.Glob}, c.Dir))
		case arg.Dynamic && (isFile || isFindOperand || looksLikePath(text)):
			c.Paths = append(c.Paths, a.pathOf(arg, c.Dir))
		case !arg.Dynamic && (isFile || isFindOperand || looksLikePath(text)):
			c.Paths = append(c.Paths, a.pathOf(arg, c.Dir))
		}
	}
}

// cd updates the directory the following commands run in. It is straight-line only: a cd on one
// side of || or in a branch is treated as if it always ran.
func (a *analyzer) cd(c *Command) {
	if filepath.Base(c.Name) == "popd" {
		a.dir = ""
		return
	}
	var target *Arg
	for i := range c.Args {
		t := c.Args[i]
		if !t.Dynamic && strings.HasPrefix(t.Text, "-") && t.Text != "-" {
			continue // -L, -P
		}
		target = &c.Args[i]
		break
	}
	switch {
	case target == nil:
		a.dir = a.home // plain `cd` goes home
	case target.Dynamic || target.Text == "-":
		a.dir = ""
	default:
		p := a.pathOf(*target, a.dir)
		a.dir = p.Abs // "" when Unknown
	}
}

// CleanPath cleans a path the way the shell means it. A path that starts with one "/" is a POSIX
// path and keeps its forward slashes (on Windows, filepath.Clean would turn "/etc" into "\etc",
// a drive-relative path, and rules written as "/dev/sd*" or "dir(/etc)" would stop matching);
// anything else, including a Windows UNC path ("//server/share"), is cleaned by filepath.Clean.
// On Unix the two agree.
func CleanPath(p string) string {
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
		return path.Clean(p)
	}
	return filepath.Clean(p)
}

// DirPath is filepath.Dir for paths CleanPath cleans: a POSIX path keeps its forward slashes, so
// DirPath("/") is "/" (on Windows filepath.Dir("/") is `\`, and a root check comparing a path
// with its parent would miss it).
func DirPath(p string) string {
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
		return path.Dir(p)
	}
	return filepath.Dir(p)
}
