package permission_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/permission"
)

func writeProject(t *testing.T, dir, body string) {
	t.Helper()
	p := filepath.Join(dir, permission.ProjectFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadProject(t *testing.T) {
	dir := t.TempDir()
	if deny, warn, err := permission.LoadProject(dir); deny != nil || warn != nil || err != nil {
		t.Errorf("no file: %v %v %v", deny, warn, err)
	}
	writeProject(t, dir, `{"theme":"x","permissions":{"deny":["bash(curl)","write"],"mode":"off","allow":["bash"],"allowWritesOutsideCWD":true,"additionalDirectories":["/"]}}`)
	deny, warn, err := permission.LoadProject(dir)
	if err != nil || !cmp.Equal(deny, []string{"bash(curl)", "write"}) {
		t.Fatalf("%v %v", deny, err)
	}
	// Everything but deny is ignored, and each key is reported once.
	if len(warn) != 4 {
		t.Fatalf("warnings: %v", warn)
	}
	for _, key := range []string{"permissions.mode", "permissions.allow", "permissions.allowWritesOutsideCWD", "permissions.additionalDirectories"} {
		found := false
		for _, w := range warn {
			found = found || (strings.Contains(w, key+" is ignored") && strings.Contains(w, "only add deny rules"))
		}
		if !found {
			t.Errorf("no warning for %s in %v", key, warn)
		}
	}

	for name, body := range map[string]string{
		"not json":         `{`,
		"deny not a list":  `{"permissions":{"deny":"bash"}}`,
		"bad rule":         `{"permissions":{"deny":["edit(x)"]}}`,
		"a directory deny": `{"permissions":{"deny":["dir(/tmp)"]}}`,
	} {
		d := t.TempDir()
		writeProject(t, d, body)
		if _, _, err := permission.LoadProject(d); err == nil || !strings.Contains(err.Error(), "permissions") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A directory where the file should be is a read error, not "no file".
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, permission.ProjectFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := permission.LoadProject(d); err == nil {
		t.Error("an unreadable file was ignored")
	}
}

func TestLoad(t *testing.T) {
	project := t.TempDir()
	writeProject(t, project, `{"permissions":{"deny":["bash(make)"],"mode":"off"}}`)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))

	// The mode: the flag, then the settings, then ask.
	cfg := permission.Config{Mode: permission.ModeOff}
	for _, tc := range []struct {
		flag string
		cfg  permission.Config
		want permission.Mode
	}{
		{"", permission.Config{}, permission.ModeAsk},
		{"", cfg, permission.ModeOff},
		{"auto", cfg, permission.ModeAuto},
		{"ask", cfg, permission.ModeAsk},
	} {
		l, err := permission.Load(permission.LoadOptions{Config: tc.cfg, Mode: tc.flag, Project: project, Logger: logger})
		if err != nil || l.Mode() != tc.want {
			t.Errorf("flag %q settings %q: %v %v, want %v", tc.flag, tc.cfg.Mode, l.Mode(), err, tc.want)
		}
	}
	if !strings.Contains(logs.String(), "permissions.mode is ignored") {
		t.Errorf("the project's mode was not reported: %s", logs.String())
	}
	if _, err := permission.Load(permission.LoadOptions{Mode: "yolo"}); err == nil || !strings.Contains(err.Error(), "--permission-mode") {
		t.Errorf("bad flag: %v", err)
	}

	// The project's rules reach the layer: a project deny rule blocks, whatever the user allows.
	l, err := permission.Load(permission.LoadOptions{Config: permission.Config{Mode: permission.ModeOff, Allow: []string{"bash(make)"}}, Project: project})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, layer: l, api: &fakeAPI{cwd: filepath.Join(t.TempDir(), "p")}}
	h.setup()
	if d := h.bash("make"); !d.Block {
		t.Errorf("project deny: %s", kind(d))
	}
	// No project and no logger are fine; a broken project file is an error.
	if _, err := permission.Load(permission.LoadOptions{Project: project}); err != nil {
		t.Error(err)
	}
	bad := t.TempDir()
	writeProject(t, bad, `{`)
	if _, err := permission.Load(permission.LoadOptions{Project: bad}); err == nil {
		t.Error("a broken project file was accepted")
	}
}
