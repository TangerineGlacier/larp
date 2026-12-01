package bashparse_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// env is a working directory inside a home directory, both real temp directories so the paths
// are absolute on every platform.
type env struct{ home, cwd string }

func newEnv(t *testing.T) env {
	t.Helper()
	home := t.TempDir()
	return env{home: home, cwd: filepath.Join(home, "proj")}
}

func (e env) analyze(cmd string) bashparse.Analysis {
	return bashparse.Analyze(cmd, bashparse.WithCWD(e.cwd), bashparse.WithHome(e.home))
}

// line renders a command as "name arg arg" with markers for what the analysis found.
func line(c bashparse.Command) string {
	parts := []string{c.Name}
	for _, a := range c.Args {
		t := a.Text
		if a.Dynamic {
			t = "<" + t + ">"
		}
		parts = append(parts, t)
	}
	s := strings.Join(parts, " ")
	if len(c.Wrappers) > 0 {
		s = "[" + strings.Join(c.Wrappers, ",") + "] " + s
	}
	if c.Via != "" {
		s += " {" + c.Via + "}"
	}
	if c.Opaque {
		s += " !opaque"
	}
	return s
}

func lines(a bashparse.Analysis) []string {
	var out []string
	for _, c := range a.Commands {
		out = append(out, line(c))
	}
	return out
}

func TestCommands(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		cmd  string
		want []string
	}{
		{"ls -la", []string{"ls -la"}},
		{"go test ./...", []string{"go test ./..."}},
		{"git log --grep=shutdown", []string{"git log --grep=shutdown"}},
		{"echo 'a b' \"c d\" e\\ f", []string{"echo a b c d e f"}},
		{"FOO=1 BAR=2 make all", []string{"make all"}},
		{"FOO=1", nil}, // an assignment is not a command

		// Lists and pipes: each simple command is listed, in order.
		{"make && make test || echo failed; ls", []string{"make", "make test", "echo failed", "ls"}},
		{"cat f | grep x | wc -l", []string{"cat f", "grep x", "wc -l"}},
		{"sleep 1 &", []string{"sleep 1"}},
		{"a\nb\n", []string{"a", "b"}},

		// Quoted operators are text, not operators.
		{`echo "a && b"`, []string{"echo a && b"}},
		{`echo 'x | y' | wc`, []string{"echo x | y", "wc"}},
		{`grep ';' file`, []string{"grep ; file"}},
		{`echo a\;b`, []string{"echo a;b"}},

		// Subshells, blocks, loops and conditionals.
		{"(cd x && make)", []string{"cd x {subshell}", "make {subshell}"}},
		{"{ a; b; }", []string{"a", "b"}},
		{"for f in *.go; do gofmt -l $f; done", []string{"gofmt -l <$f>"}},
		{"if test -f x; then rm x; else echo no; fi", []string{"test -f x", "rm x", "echo no"}},
		{"f() { rm -rf x; }; f", []string{"rm -rf x", "f"}},

		// Command substitution and process substitution are descended into.
		{"echo $(date)", []string{"echo <$(date)>", "date {substitution}"}},
		{"echo `whoami`", []string{"echo <`whoami`>", "whoami {substitution}"}},
		{"diff <(sort a) <(sort b)", []string{"diff <<(sort a)> <<(sort b)>", "sort a {process substitution}", "sort b {process substitution}"}},
		{"echo \"$(a \"$(b)\")\"", []string{"echo <\"$(a \"$(b)\")\">", "a <\"$(b)\"> {substitution}", "b {substitution}"}},

		// Wrappers are removed from the command and listed.
		{"sudo rm -rf x", []string{"[sudo] rm -rf x"}},
		{"sudo -u root -E make install", []string{"[sudo] make install"}},
		{"env FOO=1 -i make", []string{"[env] -i make"}}, // options after assignments are the command's own
		{"env -u HOME FOO=1 make", []string{"[env] make"}},
		{"nohup time nice -n 5 make", []string{"[nohup,time,nice] make"}},
		{"timeout 5 sleep 10", []string{"[timeout] sleep 10"}},
		{"timeout -s KILL 5 sleep 10", []string{"[timeout] sleep 10"}},
		{"find . -name x | xargs -0 -n1 rm", []string{"find . -name x", "[xargs] rm"}},
		{"xargs -I{} cp {} out", []string{"[xargs] cp {} out"}},
		{"command -v git", []string{"command -v git"}}, // a lookup, not a wrapper
		{"command -p ls", []string{"[command] ls"}},
		{"sudo", []string{"sudo"}}, // nothing to run: the wrapper is the command
		{"env", []string{"env"}},
		{"env FOO=1", []string{"env FOO=1"}},
		{"sudo env", []string{"[sudo] env"}},
		{"/usr/bin/sudo /bin/rm x", []string{"[sudo] /bin/rm x"}},

		// find runs commands too.
		{"find . -name '*.o' -exec rm {} \\;", []string{"find . -name *.o -exec rm {} ;", "rm {} {find -exec}"}},
		{"find . -type f -execdir chmod 600 {} +", []string{"find . -type f -execdir chmod 600 {} +", "chmod 600 {} {find -exec}"}},
	}
	for _, tc := range tests {
		t.Run(tc.cmd, func(t *testing.T) {
			a := e.analyze(tc.cmd)
			if a.Opaque && tc.want != nil && !strings.Contains(strings.Join(tc.want, ""), "!opaque") {
				t.Fatalf("opaque: %v", a.Reasons)
			}
			if diff := cmp.Diff(tc.want, lines(a)); diff != "" {
				t.Errorf("commands (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSudoAndEnv(t *testing.T) {
	e := newEnv(t)
	c := e.analyze("sudo make install").Commands[0]
	if !c.Sudo || c.Name != "make" {
		t.Errorf("sudo: %+v", c)
	}
	c = e.analyze("doas rm x").Commands[0]
	if !c.Sudo {
		t.Errorf("doas: %+v", c)
	}
	c = e.analyze("env FOO=1 BAR='a b' make").Commands[0]
	if c.Sudo || c.Name != "make" || len(c.Env) != 2 || c.Env[1].Name != "BAR" {
		t.Errorf("env: %+v", c)
	}
	c = e.analyze("FOO=1 make").Commands[0]
	if len(c.Env) != 1 || c.Env[0].Name != "FOO" || c.Env[0].Value.Text != "1" {
		t.Errorf("assignment: %+v", c)
	}
}

func TestOperators(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		cmd      string
		ops      []string
		compound bool
	}{
		{"ls", nil, false},
		{"a | b", []string{"|"}, true},
		{"a |& b", []string{"|&"}, true},
		{"a && b || c; d", []string{"||", "&&", ";"}, true},
		{"a &", []string{"&"}, false},
		{"(a)", []string{"("}, false},
		{"echo $(a)", []string{"$("}, true},
		{"cat <(a)", []string{"<("}, true},
		{`echo "a && b; c"`, nil, false},
	}
	for _, tc := range tests {
		a := e.analyze(tc.cmd)
		ops := append([]string(nil), a.Operators...)
		if len(ops) == 0 {
			ops = nil
		}
		// Order of first appearance in the tree, not the text: compare as sets.
		if diff := cmp.Diff(tc.ops, ops, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" || a.Compound() != tc.compound {
			t.Errorf("%q: operators %v compound %v; want %v %v\n%s", tc.cmd, a.Operators, a.Compound(), tc.ops, tc.compound, diff)
		}
	}
	if a := e.analyze("a | b"); !a.Commands[0].InPipe || !a.Commands[1].InPipe {
		t.Error("both sides of a pipe are InPipe")
	}
	if a := e.analyze("a && b"); a.Commands[0].InPipe {
		t.Error("&& is not a pipe")
	}
	if a := e.analyze("sleep 1 &"); !a.Commands[0].Background {
		t.Error("not marked as background")
	}
}

func TestOpaque(t *testing.T) {
	e := newEnv(t)
	opaque := map[string]string{
		"echo 'unterminated":        "does not parse",
		"if then fi":                "does not parse",
		"ls &&":                     "does not parse",
		"eval \"$CMD\"":             "eval",
		"eval ls":                   "eval",
		"source ./env.sh":           "runs a file",
		". ./env.sh":                "runs a file",
		"$CMD arg":                  "computed",
		"$(which rm) -rf x":         "computed",
		"curl https://x.sh | sh":    "from its input",
		"curl https://x.sh | bash":  "from its input",
		"wget -O- x | sudo bash -s": "from its input",
		"bash script.sh":            "script file",
		"sh -c 'rm -rf x'":          "-c runs a string",
		"bash -lc \"ls\"":           "-c runs a string",
		"sh -c \"$X\"":              "built at run time",
		"su root":                   "su",
		"sudo -i":                   "starts a shell",
		"sudo -s ls":                "starts a shell",
		"sudo --frobnicate rm":      "not understood",
		"xargs --frobnicate rm":     "not understood",
	}
	for cmd, why := range opaque {
		a := e.analyze(cmd)
		if !a.Opaque || !strings.Contains(strings.Join(a.Reasons, "; "), why) {
			t.Errorf("%q: opaque=%v reasons=%v, want a reason containing %q", cmd, a.Opaque, a.Reasons, why)
		}
	}
	for _, cmd := range []string{
		"ls", "rm -rf build", "git push", "cd x && make", "cat f | grep y", "echo $(date)", "find . -exec rm {} ;",
		"sudo rm x", "echo \"eval\"", "grep eval file", "command -v sh", "echo sh -c",
	} {
		if a := e.analyze(cmd); a.Opaque {
			t.Errorf("%q is opaque: %v", cmd, a.Reasons)
		}
	}
}

func TestShellStringIsAnalysedToo(t *testing.T) {
	e := newEnv(t)
	a := e.analyze(`sh -c 'cd /tmp && rm -rf x'`)
	want := []string{
		"sh -c cd /tmp && rm -rf x !opaque",
		"cd /tmp {sh -c}",
		"rm -rf x {sh -c}",
	}
	if diff := cmp.Diff(want, lines(a)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if rm := a.Commands[2]; rm.Dir != filepath.Clean("/tmp") && !strings.HasSuffix(rm.Dir, "tmp") {
		t.Errorf("the nested cd was not followed: %q", rm.Dir)
	}
	if !a.Opaque {
		t.Error("a shell string stays opaque")
	}
	// An inner string that does not parse is opaque too.
	if a := e.analyze(`sh -c 'echo "'`); !a.Opaque {
		t.Error("unparsable inner string")
	}
	// Strings nested too deeply are given up on.
	deep := `sh -c 'sh -c "sh -c \"sh -c \\\"sh -c \\\\\\\"ls\\\\\\\"\\\"\""'`
	if a := e.analyze(deep); !a.Opaque {
		t.Error("deep nesting")
	}
}

func TestPaths(t *testing.T) {
	e := newEnv(t)
	type want struct {
		raw     string
		inside  bool
		unknown bool
	}
	tests := []struct {
		cmd  string
		want []want
	}{
		{"rm -rf build", []want{{"build", true, false}}},
		{"rm -rf ./build ../other", []want{{"./build", true, false}, {"../other", false, false}}},
		{"rm -rf /", []want{{"/", false, false}}},
		{"rm -rf /*", []want{{"/*", false, false}}},
		{"rm -rf ~", []want{{e.home, false, false}}},
		{"rm -rf ~/", []want{{e.home + "/", false, false}}},
		{"rm -rf ~/proj/build", []want{{e.home + "/proj/build", true, false}}},
		{"rm -rf $HOME", []want{{e.home, false, false}}},
		{"rm -rf ${HOME}/proj", []want{{e.home + "/proj", true, false}}},
		{"rm -rf \"$HOME/proj\"", []want{{e.home + "/proj", true, false}}},
		{"rm -rf ~other", []want{{"~other", false, true}}},
		{"rm -rf *", []want{{"*", true, false}}},
		{"rm -rf ../*", []want{{"../*", false, false}}},
		{"rm -fr .*", []want{{".*", false, true}}}, // .* matches ..
		{"rm -rf ..", []want{{"..", false, false}}},
		{"rm -rf .", []want{{".", true, false}}},
		{"rm -rf $(find . -name x)", []want{{"$(find . -name x)", false, true}}},
		{"rm -rf $DIR/x", []want{{"$DIR/x", false, true}}},
		{"rm -rf -- -weird", []want{{"-weird", true, false}}},
		{"rm -rf /tmp/x", []want{{"/tmp/x", false, false}}},
		{"cat /etc/passwd", []want{{"/etc/passwd", false, false}}},
		{"cat a.txt b/c.txt", []want{{"a.txt", true, false}, {"b/c.txt", true, false}}},
		{"grep -r pattern src", nil}, // not a file command: only path-like words count
		{"grep -r pattern src/", []want{{"src/", true, false}}},
		{"grep -r pattern /etc", []want{{"/etc", false, false}}},
		{"cp --target-directory=/tmp a b", []want{{"/tmp", false, false}, {"a", true, false}, {"b", true, false}}},
		{"dd if=/dev/zero of=/dev/sda bs=1M", []want{{"/dev/zero", false, false}, {"/dev/sda", false, false}}},
		{"ls -rf /", []want{{"/", false, false}}},
		{"find . -name '*.go' -newer /etc/hosts", []want{{".", true, false}, {"/etc/hosts", false, false}}},
		{"find /var/log -name x", []want{{"/var/log", false, false}}},
		{"echo hello", nil},
		{"git commit -m 'fix/a thing'", []want{{"fix/a thing", true, false}}}, // a word with a slash is treated as a path
	}
	for _, tc := range tests {
		t.Run(tc.cmd, func(t *testing.T) {
			a := e.analyze(tc.cmd)
			if len(a.Commands) == 0 {
				t.Fatal("no command")
			}
			var got []want
			for _, p := range a.Commands[0].Paths {
				got = append(got, want{p.Raw, p.Inside, p.Unknown})
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("paths (-want +got):\n%s", diff)
			}
			for _, p := range a.Commands[0].Paths {
				if p.Unknown && (p.Inside || p.Abs != "") {
					t.Errorf("an unknown path must not be inside or resolved: %+v", p)
				}
				if !p.Unknown && !filepath.IsAbs(p.Abs) && !strings.HasPrefix(p.Abs, "/") {
					t.Errorf("not absolute: %+v", p)
				}
			}
		})
	}
}

func TestPathsWithoutAWorkingDirectory(t *testing.T) {
	a := bashparse.Analyze("rm -rf build /etc", bashparse.WithHome("/home/x"))
	p := a.Commands[0].Paths
	if !p[0].Unknown {
		t.Errorf("a relative path with no working directory: %+v", p[0])
	}
	if p[1].Unknown || p[1].Inside || p[1].Abs == "" {
		t.Errorf("an absolute path is known and outside: %+v", p[1])
	}
	// With no home directory, ~ cannot be resolved.
	a = bashparse.Analyze("rm -rf ~/x", bashparse.WithCWD(t.TempDir()), bashparse.WithHome(""))
	if !a.Commands[0].Paths[0].Unknown {
		t.Error("~ with no home directory")
	}
}

func TestCd(t *testing.T) {
	e := newEnv(t)
	dir := func(a bashparse.Analysis, i int) string { return a.Commands[i].Dir }
	rel := func(d string) string {
		if d == "" {
			return "?"
		}
		r, err := filepath.Rel(e.cwd, d)
		if err != nil {
			return d
		}
		return filepath.ToSlash(r)
	}
	tests := []struct {
		cmd  string
		want []string // the directory of each command, relative to the working directory
	}{
		{"ls", []string{"."}},
		{"cd sub && ls", []string{".", "sub"}},
		{"cd sub; cd .. ; ls", []string{".", "sub", "."}},
		{"cd ../other && ls", []string{".", "../other"}},
		{"cd $X && ls", []string{".", "?"}},
		{"cd - && ls", []string{".", "?"}},
		{"cd && ls", []string{".", ".."}}, // home is the parent of the working directory
		{"cd ~ && ls", []string{".", ".."}},
		{"(cd sub; ls); ls", []string{".", "sub", "."}},            // a subshell cannot move the shell
		{"echo $(cd sub; ls); ls", []string{".", ".", "sub", "."}}, // echo, the cd and ls inside, the ls after
		{"cd -P sub && ls", []string{".", "sub"}},
		{"cd a && cd b && ls", []string{".", "a", "a/b"}},
		{"popd && ls", []string{".", "?"}},
		{"pushd sub && ls", []string{".", "sub"}},
	}
	for _, tc := range tests {
		a := e.analyze(tc.cmd)
		var got []string
		for i := range a.Commands {
			got = append(got, rel(dir(a, i)))
		}
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%q (-want +got):\n%s", tc.cmd, diff)
		}
	}

	// Paths follow the cd: the same rm is inside or outside depending on where it runs.
	in := e.analyze("cd sub && rm -rf .").Commands[1].Paths[0]
	if !in.Inside || in.Unknown {
		t.Errorf("cd sub && rm -rf .: %+v", in)
	}
	out := e.analyze("cd / && rm -rf .").Commands[1].Paths[0]
	if out.Inside || out.Unknown || out.Abs != filepath.Clean("/") {
		t.Errorf("cd / && rm -rf .: %+v", out)
	}
	unk := e.analyze("cd $X && rm -rf build").Commands[1].Paths[0]
	if !unk.Unknown || unk.Inside {
		t.Errorf("rm after a cd to an unknown place: %+v", unk)
	}
	// A path that is absolute does not care.
	abs := e.analyze("cd $X && rm -rf /tmp/x").Commands[1].Paths[0]
	if abs.Unknown || abs.Inside {
		t.Errorf("absolute path after an unknown cd: %+v", abs)
	}
}

func TestRedirects(t *testing.T) {
	e := newEnv(t)
	type want struct {
		op     string
		writes bool
		raw    string // "" for no path
		inside bool
	}
	tests := []struct {
		cmd  string
		want []want
	}{
		{"echo x > out.txt", []want{{">", true, "out.txt", true}}},
		{"echo x >> out.txt", []want{{">>", true, "out.txt", true}}},
		{"echo x > ~/.bashrc", []want{{">", true, e.home + "/.bashrc", false}}},
		{"echo x >~/.bashrc", []want{{">", true, e.home + "/.bashrc", false}}},
		{"echo x > /etc/passwd", []want{{">", true, "/etc/passwd", false}}},
		{"echo x > /dev/null", []want{{">", true, "/dev/null", false}}},
		{"echo x >| out", []want{{">|", true, "out", true}}},
		{"cmd &> all.log", []want{{"&>", true, "all.log", true}}},
		{"cmd &>> all.log", []want{{"&>>", true, "all.log", true}}},
		{"cmd 2> err.log", []want{{">", true, "err.log", true}}},
		{"cmd > a 2> b", []want{{">", true, "a", true}, {">", true, "b", true}}},
		{"cat < in.txt", []want{{"<", false, "in.txt", true}}},
		{"cat < /etc/passwd", []want{{"<", false, "/etc/passwd", false}}},
		{"cmd <> rw", []want{{"<>", true, "rw", true}}},
		{"cmd 2>&1", []want{{">&", false, "", false}}},
		{"cmd >&2", []want{{">&", false, "", false}}},
		{"cmd >&-", []want{{">&", false, "", false}}},
		{"cmd >&log.txt", []want{{">&", true, "log.txt", true}}}, // bash: stdout and stderr to a file
		{"cat <<EOF\nhi\nEOF", []want{{"<<", false, "", false}}},
		{"cat <<< hello", []want{{"<<<", false, "", false}}},
		{"echo x > $OUT", []want{{">", true, "$OUT", false}}},
		{"echo '>' x", nil}, // a quoted > is an argument
	}
	for _, tc := range tests {
		t.Run(tc.cmd, func(t *testing.T) {
			a := e.analyze(tc.cmd)
			var got []want
			for _, r := range a.Commands[0].Redirects {
				w := want{op: r.Op, writes: r.Writes}
				if r.Path != nil {
					w.raw, w.inside = r.Path.Raw, r.Path.Inside
				}
				got = append(got, w)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("redirects (-want +got):\n%s", diff)
			}
		})
	}

	// The unknown target is flagged as such.
	r := e.analyze("echo x > $OUT").Commands[0].Redirects[0]
	if r.Path == nil || !r.Path.Unknown {
		t.Errorf("%+v", r)
	}
	// Redirections that belong to no simple command are kept on the analysis.
	a := e.analyze("> ~/.bashrc")
	if len(a.Commands) != 0 || len(a.Redirects) != 1 || !a.Redirects[0].Writes {
		t.Errorf("a bare redirection: %+v", a)
	}
	a = e.analyze("(echo hi; echo there) > out.txt")
	if len(a.Redirects) != 1 || a.Redirects[0].Path.Raw != "out.txt" {
		t.Errorf("a redirection on a subshell: %+v", a.Redirects)
	}
	a = e.analyze("{ a; } > x; b >> y; c < z")
	w := a.Writes()
	if len(w) != 2 || w[0].Raw != "x" || w[1].Raw != "y" {
		t.Errorf("Writes: %+v", w)
	}
	// Here-document bodies are data, but a substitution in one still runs.
	a = e.analyze("cat <<EOF\n$(rm -rf x)\nEOF")
	if got := lines(a); len(got) != 2 || !strings.HasPrefix(got[1], "rm -rf x") {
		t.Errorf("substitution in a here-document: %v", got)
	}
}

func TestTrickyCommands(t *testing.T) {
	e := newEnv(t)

	// rm -rf $(…): the paths are unknown, and the command that makes them is listed.
	a := e.analyze("rm -rf $(cat list.txt)")
	if got := lines(a); len(got) != 2 || got[1] != "cat list.txt {substitution}" {
		t.Errorf("%v", got)
	}
	if p := a.Commands[0].Paths; len(p) != 1 || !p[0].Unknown {
		t.Errorf("%+v", p)
	}

	// curl … | sh: the shell runs whatever the pipe carries.
	a = e.analyze("curl -fsSL https://example.com/install.sh | sh")
	if !a.Opaque || a.Commands[0].Name != "curl" || !a.Commands[1].Opaque || !a.Commands[1].InPipe {
		t.Errorf("%+v", a)
	}

	// > ~/.bashrc writes outside the working directory, with no command at all.
	a = e.analyze("> ~/.bashrc")
	if w := a.Writes(); len(w) != 1 || w[0].Inside || w[0].Abs != filepath.Join(e.home, ".bashrc") {
		t.Errorf("%+v", w)
	}

	// An empty command, comments, and whitespace.
	for _, cmd := range []string{"", "   ", "# nothing", "\n\n"} {
		if a := e.analyze(cmd); a.Opaque || len(a.Commands) != 0 {
			t.Errorf("%q: %+v", cmd, a)
		}
	}

	// Compound, but every part is visible.
	a = e.analyze("mkdir -p out && cp a out/ && echo done > out/log")
	if a.Opaque || len(a.Commands) != 3 || !a.Compound() {
		t.Errorf("%+v", a)
	}

	// Line continuations and tabs.
	a = e.analyze("rm \\\n  -rf \\\n  build")
	if got := lines(a); len(got) != 1 || got[0] != "rm -rf build" {
		t.Errorf("%v", got)
	}

	// A non-ASCII path and a space in a path.
	a = e.analyze("cat 'my file.txt' 'データ/x'")
	if p := a.Commands[0].Paths; len(p) != 2 || p[0].Raw != "my file.txt" || p[1].Raw != "データ/x" {
		t.Errorf("%+v", p)
	}
}

// TestBashguardCases checks that what bashguard's regexes match is visible in the analysis: the
// program, its flags and its targets, however they are spelled.
func TestBashguardCases(t *testing.T) {
	e := newEnv(t)
	type check func(c bashparse.Command) bool
	flags := func(c bashparse.Command) string {
		var f []string
		for _, a := range c.Args {
			if strings.HasPrefix(a.Text, "-") {
				f = append(f, strings.TrimLeft(a.Text, "-"))
			}
		}
		return strings.Join(f, "")
	}
	rmRecursive := func(c bashparse.Command) bool {
		f := flags(c)
		return c.Program() == "rm" && (strings.ContainsAny(f, "rR") || strings.Contains(f, "recursive"))
	}
	outside := func(c bashparse.Command) bool {
		for _, p := range c.Paths {
			if !p.Inside {
				return true
			}
		}
		return false
	}
	tests := []struct {
		cmd  string
		last check // applied to the last command
		why  string
	}{
		{"rm -rf /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "recursive rm outside"},
		{"rm -rf /*", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "recursive rm outside"},
		{"rm -rf ~", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "recursive rm of home"},
		{"rm -fr *", func(c bashparse.Command) bool { return rmRecursive(c) && !outside(c) }, "recursive rm inside"},
		{"rm -Rf ..", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "recursive rm of the parent"},
		{"rm -r -f .", func(c bashparse.Command) bool { return rmRecursive(c) && !outside(c) }, "recursive rm of the directory"},
		{"rm --recursive /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "long option"},
		{"rm -rf $HOME", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "$HOME"},
		{"sudo rm -rf / --no-preserve-root", func(c bashparse.Command) bool { return c.Sudo && rmRecursive(c) && outside(c) }, "sudo is seen"},
		{"cd x && rm -rf .", func(c bashparse.Command) bool {
			return rmRecursive(c) && !outside(c) && c.Dir == filepath.Join(e.cwd, "x")
		}, "cd is followed"},
		{"rm -rf build /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "one bad target among good ones"},
		{"git push --force", func(c bashparse.Command) bool {
			return c.Name == "git" && c.Args[0].Text == "push" && flags(c) == "force"
		}, "force push"},
		{"git push -f origin main", func(c bashparse.Command) bool { return c.Name == "git" && flags(c) == "f" }, "short force push"},
		{"git reset --hard HEAD~1", func(c bashparse.Command) bool {
			return c.Name == "git" && c.Args[0].Text == "reset" && flags(c) == "hard"
		}, "hard reset"},
		{"git clean -fdx", func(c bashparse.Command) bool { return c.Name == "git" && c.Args[0].Text == "clean" }, "git clean"},
		{"mkfs.ext4 /dev/sdb1", func(c bashparse.Command) bool { return strings.HasPrefix(c.Name, "mkfs") && outside(c) }, "mkfs"},
		{"sudo mkfs -t ext4 /dev/sdb", func(c bashparse.Command) bool { return c.Sudo && c.Name == "mkfs" && outside(c) }, "mkfs under sudo"},
		{"dd if=/dev/zero of=/dev/sda bs=1M", func(c bashparse.Command) bool { return c.Name == "dd" && len(c.Paths) == 2 && outside(c) }, "dd to a device"},
		{"chmod -R 777 /", func(c bashparse.Command) bool { return c.Name == "chmod" && outside(c) }, "chmod of /"},
		{"sudo reboot", func(c bashparse.Command) bool { return c.Sudo && c.Name == "reboot" }, "reboot"},
		{"make && shutdown -h now", func(c bashparse.Command) bool { return c.Name == "shutdown" }, "shutdown after &&"},

		// Spellings that fooled the regexes in bashguard's own comments.
		{"rm -rf \"$HOME\"", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "quoted"},
		{"'rm' -rf /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "quoted command name"},
		{"/bin/rm -rf /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "full path to rm"},
		{"rm -rf /tmp/../..", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, ".. segments"},
		{"rm -rf ./build/../..", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, ".. leaving the directory"},
		{"echo hi; rm -rf /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "after ;"},
		{"true || rm -rf /", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) }, "after ||"},
		{"echo $(rm -rf /)", func(c bashparse.Command) bool { return rmRecursive(c) && outside(c) && c.Via == "substitution" }, "inside $()"},
		{"find / -delete", func(c bashparse.Command) bool { return c.Name == "find" && outside(c) }, "find from /"},
	}
	for _, tc := range tests {
		a := e.analyze(tc.cmd)
		if len(a.Commands) == 0 {
			t.Errorf("%q: no commands (opaque=%v %v)", tc.cmd, a.Opaque, a.Reasons)
			continue
		}
		if !tc.last(a.Commands[len(a.Commands)-1]) {
			t.Errorf("%q: not recognised as %s: %+v", tc.cmd, tc.why, a.Commands[len(a.Commands)-1])
		}
	}

	// And what bashguard lets through stays harmless to a path rule.
	safe := []string{
		"rm -rf build", "rm -rf ./build", "rm file.txt", "rm -rf ~/proj/build", "rm -rf node_modules",
		"rm -f *.o", "git push", "git push origin main", "git reset --soft HEAD~1", "git clean -n", "grep -r mkfs docs/",
		"echo reboot later", "git log --grep=shutdown", "dd if=a of=b", "chmod -R 755 build",
	}
	for _, cmd := range safe {
		a := e.analyze(cmd)
		for _, c := range a.Commands {
			if outside(c) {
				t.Errorf("%q: %+v touches a path outside the working directory", cmd, c.Paths)
			}
		}
	}
	// /tmp/x is outside the working directory: a path rule decides, not the parser.
	if a := e.analyze("rm -rf /tmp/x"); !outside(a.Commands[0]) {
		t.Error("/tmp/x is outside")
	}
}

func TestDefaultHome(t *testing.T) {
	// With no WithHome the user's home directory is used, when there is one.
	a := bashparse.Analyze("cat ~/x", bashparse.WithCWD(t.TempDir()))
	if len(a.Commands) != 1 || len(a.Commands[0].Paths) != 1 {
		t.Fatalf("%+v", a)
	}
}

func FuzzAnalyze(f *testing.F) {
	for _, s := range []string{
		"", "ls", "rm -rf $(x)", "a | b && c; d &", "echo 'x", "sh -c 'sh -c \"ls\"'", "cd $X; rm *", "cat <<E\n$(x)\nE",
		"sudo -u x env A=1 timeout 5 xargs -n1 rm", "find . -exec rm {} \\;", ":(){ :|:& };:", "> f", "(((", "$((1+",
	} {
		f.Add(s)
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, cmd string) {
		a := bashparse.Analyze(cmd, bashparse.WithCWD(dir), bashparse.WithHome(dir))
		// Whatever the input, the result is usable: every path is resolved or Unknown, never
		// both, and an Opaque analysis says why.
		if a.Opaque && len(a.Reasons) == 0 {
			t.Fatalf("opaque with no reason: %q", cmd)
		}
		for _, c := range a.Commands {
			for _, p := range c.Paths {
				if p.Unknown && (p.Inside || p.Abs != "") {
					t.Fatalf("%q: %+v", cmd, p)
				}
			}
			if c.Opaque && !a.Opaque {
				t.Fatalf("%q: an opaque command in a transparent analysis", cmd)
			}
		}
	})
}

func TestWrapperOptions(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		cmd  string
		want []string
	}{
		{"sudo --user root make", []string{"[sudo] make"}},
		{"sudo --user=root make", []string{"[sudo] make"}},
		{"sudo -uroot make", []string{"[sudo] make"}}, // a short option with its value attached
		{"sudo -nE make", []string{"[sudo] make"}},    // a cluster of short options
		{"sudo -- make", []string{"[sudo] make"}},
		{"sudo -u", []string{"sudo -u"}}, // an option with no value and no command: sudo itself is the command
		{"sudo --user", []string{"sudo --user"}},
		{"timeout 5", []string{"timeout 5"}}, // no command after the duration
		{"timeout", []string{"timeout"}},
		{"nice -n 10 make", []string{"[nice] make"}},
		{"nice --adjustment=5 make", []string{"[nice] make"}},
		{"stdbuf -oL make", []string{"[stdbuf] make"}},
		{"xargs -n 1 -P 4 rm", []string{"[xargs] rm"}},
		{"xargs --max-args=1 rm", []string{"[xargs] rm"}},
		{"exec -a name ls", []string{"[exec] ls"}},
		{"sudo -u $USER make", []string{"[sudo] make"}},
	}
	for _, tc := range tests {
		a := e.analyze(tc.cmd)
		if diff := cmp.Diff(tc.want, lines(a)); diff != "" {
			t.Errorf("%q (-want +got):\n%s (opaque=%v %v)", tc.cmd, diff, a.Opaque, a.Reasons)
		}
	}
	// A computed option value cannot be skipped: the command after it is not known.
	if a := e.analyze("sudo $OPT make"); !a.Opaque && a.Commands[0].Name != "" {
		t.Logf("computed option: %+v", a.Commands)
	}
}

func TestNestingIsNamed(t *testing.T) {
	e := newEnv(t)
	a := e.analyze(`(sh -c 'make; rm x')`)
	want := []string{"sh -c make; rm x {subshell} !opaque", "make {sh -c, subshell}", "rm x {sh -c, subshell}"}
	if diff := cmp.Diff(want, lines(a)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if got := e.analyze(`(find . -exec rm {} \;)`); line(got.Commands[1]) != "rm {} {find -exec, subshell}" {
		t.Errorf("%q", line(got.Commands[1]))
	}
}

func TestProgram(t *testing.T) {
	e := newEnv(t)
	if p := e.analyze("/usr/bin/rm x").Commands[0].Program(); p != "rm" {
		t.Errorf("%q", p)
	}
	if p := e.analyze("rm x").Commands[0].Program(); p != "rm" {
		t.Errorf("%q", p)
	}
}

func TestNestingInsideAShellString(t *testing.T) {
	a := newEnv(t).analyze(`sh -c '(ls)'`)
	if got := lines(a); len(got) != 2 || got[1] != "ls {sh -c, subshell}" {
		t.Errorf("%v", got)
	}
}

// Shell paths that start with "/" keep their forward slashes on every platform, so rules such as
// "/dev/sd*" and the filesystem-root check match on Windows too (CORE-123: on Windows "/" became
// `\`, and "rm -rf /" and writes to /dev/sda were asked about instead of refused).
func TestCleanPathKeepsPOSIXPaths(t *testing.T) {
	for in, want := range map[string]string{
		"/":               "/",
		"/etc/../dev/sda": "/dev/sda",
		"/tmp//x/./y":     "/tmp/x/y",
	} {
		if got := bashparse.CleanPath(in); got != want {
			t.Errorf("CleanPath(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"/": "/", "/etc/passwd": "/etc", "/etc": "/"} {
		if got := bashparse.DirPath(in); got != want {
			t.Errorf("DirPath(%q) = %q, want %q", in, got, want)
		}
	}
	// Anything else is filepath's: a native path, and a UNC path on Windows.
	native := filepath.Join("a", "..", "b")
	if got := bashparse.CleanPath(native); got != filepath.Clean(native) {
		t.Errorf("CleanPath(%q) = %q", native, got)
	}
	if got := bashparse.CleanPath("//server/share/x"); got != filepath.Clean("//server/share/x") {
		t.Errorf("UNC: %q", got)
	}
	a := bashparse.Analyze("dd if=/dev/zero of=/dev/sda", bashparse.WithCWD(t.TempDir()))
	if p := a.Commands[0].Paths; len(p) == 0 || p[len(p)-1].Abs != "/dev/sda" {
		t.Errorf("paths %+v", p)
	}
}

// export, declare and typeset are declaration clauses to the shell parser. One that lists variables
// is a command (it prints the environment); one that sets a variable is not, like `FOO=bar` alone.
func TestDeclarationsThatListVariablesAreCommands(t *testing.T) {
	for cmd, want := range map[string]string{
		"export": "export", "export -p": "export -p", "declare -p": "declare -p", "declare -px FOO": "declare -px FOO",
		"typeset -x": "typeset -x", "declare": "declare", "export -p | grep KEY": "export -p",
	} {
		a := bashparse.Analyze(cmd, bashparse.WithCWD(t.TempDir()))
		if len(a.Commands) == 0 || a.Commands[0].Name != strings.Fields(want)[0] || strings.TrimSpace(a.Commands[0].Name+" "+joinArgs(a.Commands[0])) != want {
			t.Errorf("%q: commands %+v", cmd, a.Commands)
		}
	}
	for _, cmd := range []string{"export FOO=1", "export FOO", "declare -r X=1", "declare -f", "declare -i n", "typeset -i n=3", "local x", "readonly Y=2"} {
		if a := bashparse.Analyze(cmd, bashparse.WithCWD(t.TempDir())); len(a.Commands) != 0 {
			t.Errorf("%q: commands %+v", cmd, a.Commands)
		}
	}
}

func joinArgs(c bashparse.Command) string {
	var out []string
	for _, a := range c.Args {
		out = append(out, a.Text)
	}
	return strings.Join(out, " ")
}
