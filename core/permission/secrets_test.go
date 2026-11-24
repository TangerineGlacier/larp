package permission

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// TestSecretsAreAskedAbout: Options.Secrets (larp's own auth.json, wherever LARP_HOME is) are
// asked about like ~/.ssh, in ask and auto mode, even when they are inside the working directory.
func TestSecretsAreAskedAbout(t *testing.T) {
	cwd := t.TempDir()
	secret := filepath.Join(cwd, "larp-home", "auth.json")
	l, err := New(Options{Config: Config{Mode: ModeAsk}, Home: t.TempDir(), Secrets: []string{secret}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Call{
		{ToolName: "read", Args: json.RawMessage(`{"path":"larp-home/auth.json"}`), CWD: cwd, Mode: ModeAsk},
		{ToolName: "bash", Args: json.RawMessage(`{"command":"cat larp-home/auth.json"}`), CWD: cwd, Mode: ModeAsk},
	} {
		got := l.prepare(c, l.scope(cwd, nil))
		if len(got.Sensitive) != 1 || got.Sensitive[0] != secret {
			t.Errorf("%s: sensitive %v, want %s", c.ToolName, got.Sensitive, secret)
		}
	}
	other := l.prepare(Call{ToolName: "read", Args: json.RawMessage(`{"path":"larp-home/notes.json"}`), CWD: cwd}, l.scope(cwd, nil))
	if len(other.Sensitive) != 0 {
		t.Errorf("a neighbour of the secret is sensitive: %v", other.Sensitive)
	}
}

// TestRelativeSecret: a secret given as a relative path (LARP_HOME=.larp-dev, --home ./h) is
// still asked about; it is made absolute against the process's working directory.
func TestRelativeSecret(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	l, err := New(Options{Config: Config{Mode: ModeAsk}, Home: t.TempDir(), Secrets: []string{"larp-home/auth.json"}})
	if err != nil {
		t.Fatal(err)
	}
	got := l.prepare(Call{ToolName: "read", Args: json.RawMessage(`{"path":"larp-home/auth.json"}`), CWD: cwd, Mode: ModeAsk}, l.scope(cwd, nil))
	if want := filepath.Join(cwd, "larp-home", "auth.json"); len(got.Sensitive) != 1 || got.Sensitive[0] != want {
		t.Errorf("sensitive %v, want %s", got.Sensitive, want)
	}
}
