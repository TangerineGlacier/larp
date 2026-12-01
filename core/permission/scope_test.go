package permission_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/permission"
)

func TestAdditionalDirectories(t *testing.T) {
	home := t.TempDir()
	other := filepath.Join(home, "other")
	cases := map[string]struct {
		tool string
		args obj
		want string
	}{
		"read in an additional directory":    {"read", obj{"path": filepath.Join(other, "a.txt")}, "allow"},
		"cat through a relative path":        {"bash", obj{"command": "cat ../other/a.txt"}, "allow"},
		"ls of a ~ directory":                {"bash", obj{"command": "ls ~/notes"}, "allow"},
		"a write there is not refused":       {"write", obj{"path": filepath.Join(other, "b.txt")}, "ask"},
		"a write elsewhere still is":         {"write", obj{"path": filepath.Join(home, "else", "b.txt")}, "block"},
		"a read elsewhere is asked":          {"read", obj{"path": filepath.Join(home, "else", "b.txt")}, "ask"},
		"credentials there are still asked":  {"read", obj{"path": filepath.Join(other, ".env")}, "ask"},
		"a redirect into it needs a rule":    {"bash", obj{"command": "echo hi > ../other/x"}, "ask"},
		"a directory above it is not inside": {"bash", obj{"command": "ls ~"}, "ask"},
	}
	for name, tc := range cases {
		h := newHarness(t, permission.Options{Config: permission.Config{
			Mode: permission.ModeAsk, AdditionalDirectories: []string{other, "~/notes"},
		}, Home: home})
		if got := kind(h.call(tc.tool, tc.args)); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestAdditionalDirectoriesAreValidated(t *testing.T) {
	for _, c := range []permission.Config{
		{AdditionalDirectories: []string{"relative/dir"}},
		{Deny: []string{"dir(/tmp)"}},
		{Allow: []string{"dir(relative)"}},
		{Allow: []string{"dir"}},
	} {
		if err := c.Validate(); err == nil {
			t.Errorf("%+v is valid", c)
		}
	}
	for _, c := range []permission.Config{
		{AdditionalDirectories: []string{"/srv/data", "~/notes", "~"}},
		{Allow: []string{"dir(/var/log)"}},
	} {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	r, err := permission.ParseRule(" dir( /var/log/ ) ")
	if err != nil || r.Dir != "/var/log" || r.String() != "dir(/var/log)" || r.Tool != "" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestSensitivePath(t *testing.T) {
	home := "/home/dev"
	for p, want := range map[string]bool{
		"/home/dev/.ssh/id_rsa": true, "/home/dev/.ssh": true, "/home/dev/.aws/credentials": true,
		"/home/dev/.config/gh/hosts.yml": true, "/home/dev/.docker/config.json": true, "/home/dev/.netrc": true,
		"/etc/shadow": true, "/etc/sudoers.d/x": true, "/work/proj/.env": true, "/work/proj/.env.local": true,
		"/work/proj/.env.example": false, "/work/proj/.envrc": false, "/home/dev/.config/nvim/init.lua": false,
		"/etc/passwd": false, "/home/dev/.sshx": false, "": false,
	} {
		if got := permission.SensitivePath(p, home); got != want {
			t.Errorf("%q: %v, want %v", p, got, want)
		}
	}
}

func TestSensitivePathsAreAskedAbout(t *testing.T) {
	cases := []struct {
		mode permission.Mode
		tool string
		args obj
		want string
	}{
		{permission.ModeAsk, "read", obj{"path": ".env"}, "ask"},
		{permission.ModeAsk, "bash", obj{"command": "cat .env"}, "ask"},
		{permission.ModeAsk, "bash", obj{"command": "grep KEY .env.production"}, "ask"},
		{permission.ModeAsk, "bash", obj{"command": "cat .env.example"}, "allow"},
		{permission.ModeAsk, "read", obj{"path": "src/main.go"}, "allow"},
		{permission.ModeAuto, "read", obj{"path": "~/.aws/credentials"}, "ask"},
		{permission.ModeAuto, "write", obj{"path": ".env"}, "ask"},
		{permission.ModeOff, "read", obj{"path": "~/.ssh/id_rsa"}, "allow"},
	}
	for _, tc := range cases {
		spy := &decideSpy{acts: true, verdict: permission.Verdict{Action: permission.Allow}}
		h := newHarness(t, permission.Options{Config: permission.Config{Mode: tc.mode}, Auto: spy})
		d := h.call(tc.tool, tc.args)
		if got := kind(d); got != tc.want {
			t.Errorf("%s %s %v: %s, want %s", tc.mode, tc.tool, tc.args, got, tc.want)
			continue
		}
		if d.Ask != nil && (d.Ask.Tier != "high" || !strings.Contains(d.Ask.Message, "can hold credentials")) {
			t.Errorf("%s %v: %+v", tc.tool, tc.args, d.Ask)
		}
		if len(spy.calls) != 0 {
			t.Errorf("%s %v: the classifier was asked about credentials", tc.tool, tc.args)
		}
	}
	// A rule that names the command is the user's choice.
	h := newHarness(t, permission.Options{Config: permission.Config{Mode: permission.ModeAsk, Allow: []string{"bash(cat)"}}})
	if got := kind(h.bash("cat .env")); got != "allow" {
		t.Errorf("an allow rule for cat: %s", got)
	}
}

func TestTheClassifierIsToldWhatIsOutside(t *testing.T) {
	spy := &decideSpy{acts: true}
	h := newHarness(t, permission.Options{Config: permission.Config{Mode: permission.ModeAuto}, Auto: spy})
	h.bash("cat /var/log/syslog /dev/null src/a.go")
	h.call("read", obj{"path": "/etc/hosts"})
	h.call("write", obj{"path": "a.txt"})
	if len(spy.calls) != 3 {
		t.Fatalf("%d calls", len(spy.calls))
	}
	if got := spy.calls[0].Outside; !slices.Equal(got, []string{"/var/log/syslog"}) {
		t.Errorf("bash: outside %v", got)
	}
	if got := spy.calls[1].Outside; !slices.Equal(got, []string{"/etc/hosts"}) || spy.calls[1].Path.Inside {
		t.Errorf("read: outside %v, path %+v", got, spy.calls[1].Path)
	}
	if got := spy.calls[2].Outside; got != nil {
		t.Errorf("write inside: outside %v", got)
	}
}

func TestAllowAlwaysGrantsADirectory(t *testing.T) {
	h := newHarness(t, withMode(permission.ModeAsk))
	logs := filepath.Join(h.home, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	// Bash reads a backslash as an escape, so paths in commands use forward slashes (Windows takes them).
	sh := filepath.ToSlash
	d := h.bash("tail -50 " + sh(filepath.Join(logs, "app.log")))
	if kind(d) != "ask" || d.Ask.Rule != "dir("+logs+")" {
		t.Fatalf("%s %+v", kind(d), d.Ask)
	}
	answer(d, contract.AllowAlways, contract.ByUser, d.Ask.Rule)
	for _, c := range []string{"cat " + sh(filepath.Join(logs, "other.log")), "ls " + sh(logs), "grep -r ERROR " + sh(logs)} {
		if got := kind(h.bash(c)); got != "allow" {
			t.Errorf("after the grant, %q is %s", c, got)
		}
	}
	if got := kind(h.call("read", obj{"path": filepath.Join(logs, "x")})); got != "allow" {
		t.Errorf("read tool after the grant: %s", got)
	}
	if got := kind(h.call("write", obj{"path": filepath.Join(logs, "x")})); got != "ask" {
		t.Errorf("write after the grant: %s (it is inside now, so asked, not refused)", got)
	}
	// The grant is in the session and comes back on resume.
	var g struct{ Rule string }
	if raw := h.api.entries[permission.GrantEntryType]; len(raw) != 1 || json.Unmarshal(raw[0], &g) != nil || g.Rule != "dir("+logs+")" {
		t.Fatalf("grant entries %s", raw)
	}
	h.setup()
	if got := kind(h.bash("cat " + sh(filepath.Join(logs, "y")))); got != "allow" {
		t.Errorf("after resume: %s", got)
	}

	// A directory is offered only when it is enough, and never a broad one or for credentials.
	h2 := newHarness(t, withMode(permission.ModeAsk))
	for cmd, rule := range map[string]string{
		"cat " + sh(filepath.Join(h2.home, "notes.txt")): "bash(cat " + sh(filepath.Join(h2.home, "notes.txt")) + ")", // the home directory itself
		"cat /etc/hosts && make":                         "bash(cat /etc/hosts); bash(make)",                          // make is not a read
		"cat ~/.ssh/config":                              "bash(cat " + h2.home + "/.ssh/config)",                     // bash puts the home directory before the rest as written
		"cp /etc/hosts .":                                "bash(cp /etc/hosts .)",
	} {
		if d := h2.bash(cmd); d.Ask == nil || d.Ask.Rule != rule {
			t.Errorf("%q offers %+v, want %q", cmd, d.Ask, rule)
		}
	}
	// With the working directory outside the home directory, home and the directories above it
	// are still never offered.
	h3 := newHarness(t, withMode(permission.ModeAsk))
	h3.api.cwd = t.TempDir()
	for _, p := range []string{filepath.Join(h3.home, "notes.txt"), filepath.Join(filepath.Dir(h3.home), "x")} {
		if d := h3.call("read", obj{"path": p}); d.Ask == nil || d.Ask.Rule != "" {
			t.Errorf("read %s offers %+v", p, d.Ask)
		}
	}
	if d := h3.call("read", obj{"path": filepath.Join(h3.home, "docs", "a.md")}); d.Ask == nil || d.Ask.Rule != "dir("+filepath.Join(h3.home, "docs")+")" {
		t.Errorf("a directory under home: %+v", d.Ask)
	}
}
