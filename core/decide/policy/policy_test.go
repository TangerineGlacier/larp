package policy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

var backends = []string{"jev", "local", "frontier"}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDefaults(t *testing.T) {
	p := Defaults()
	if len(p.Hooks) != len(Hooks) {
		t.Fatalf("%d hooks", len(p.Hooks))
	}
	for _, h := range Hooks {
		hp := p.Hook(h)
		if hp.Mode != ModeShadow || time.Duration(hp.Timeout) != DefaultTimeout || hp.Active() || hp.Acts() {
			t.Errorf("%s: %+v", h, hp)
		}
	}
	if off := p.Hook("nope"); off.Mode != ModeOff || off.Active() {
		t.Errorf("unlisted hook: %+v", off)
	}
}

func TestLoadWithoutFiles(t *testing.T) {
	l, err := Load(LoadOptions{Home: t.TempDir(), Project: t.TempDir(), Backends: backends})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Files) != 0 || len(l.Warnings) != 0 || len(l.Policy.Hooks) != len(Hooks) {
		t.Errorf("%+v", l)
	}
	if !strings.Contains(l.Describe(), "built-in defaults") {
		t.Errorf("describe: %s", l.Describe())
	}
	if _, err := Load(LoadOptions{}); err != nil {
		t.Errorf("no directories: %v", err)
	}
}

const userFile = `{
  "hooks": {
    "permission": {
      "mode": "on",
      "tiers": ["jev", "local"],
      "floors": [0.8],
      "thresholds": {"intent_mismatch": 0.7, "flag": 0.6},
      "timeout": "2s",
      "actions": {"auto": {"read": "allow", "external": "ask", "destructive": "ask"}}
    },
    "route": {"mode": "off"},
    "escalate": {"tiers": ["local"]}
  }
}`

func TestLoadUserFile(t *testing.T) {
	home := t.TempDir()
	write(t, home, FileName, userFile)
	l, err := Load(LoadOptions{Home: home, Backends: backends})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Files) != 1 || l.Files[0] != filepath.Join(home, FileName) {
		t.Errorf("files %v", l.Files)
	}
	perm := l.Policy.Hook(HookPermission)
	want := HookPolicy{
		Mode: ModeOn, Tiers: []string{"jev", "local"}, Floors: []float64{0.8},
		Thresholds: map[string]float64{"intent_mismatch": 0.7, "flag": 0.6}, Timeout: Duration(2 * time.Second),
		Actions: map[string]map[string]Action{"auto": {"read": ActionAllow, "external": ActionAsk, "destructive": ActionAsk}},
	}
	if diff := cmp.Diff(want, perm); diff != "" {
		t.Errorf("permission (-want +got):\n%s", diff)
	}
	if !perm.Active() || !perm.Acts() {
		t.Error("permission should be active and acting")
	}
	if r := l.Policy.Hook(HookRoute); r.Mode != ModeOff || r.Active() {
		t.Errorf("route %+v", r)
	}
	// A hook the file only names keeps its defaults for the rest.
	if e := l.Policy.Hook(HookEscalate); e.Mode != ModeShadow || !e.Active() || e.Timeout != Duration(DefaultTimeout) || e.Acts() {
		t.Errorf("escalate %+v", e)
	}
	if l.Policy.Hook(HookCompact).Active() {
		t.Error("untouched hook is active")
	}

	// The JSON in the description is a valid policy file that loads back to the same policy.
	desc := l.Describe()
	if !strings.Contains(desc, "# "+l.Files[0]) {
		t.Errorf("describe lacks the file:\n%s", desc)
	}
	var body strings.Builder
	for _, line := range strings.Split(desc, "\n") {
		if !strings.HasPrefix(line, "#") {
			body.WriteString(line + "\n")
		}
	}
	back, err := Parse("described", []byte(body.String()), backends)
	if err != nil {
		t.Fatalf("described policy does not parse: %v\n%s", err, desc)
	}
	if diff := cmp.Diff(l.Policy, back); diff != "" {
		t.Errorf("round trip (-want +got):\n%s", diff)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []string
	}{
		{"unknown top key", "{\n  \"hooks\": {},\n  \"extra\": 1\n}", []string{"x.json:3", `unknown key "extra"`}},
		{"unknown hook", "{\"hooks\": {\n\"permision\": {}}}", []string{"x.json:2", `unknown key "permision"`, "permission"}},
		{"unknown hook key", "{\"hooks\": {\"permission\": {\n\n\"url\": \"http://x\"}}}", []string{"x.json:3", `unknown key "url"`, "hooks.permission", "tiers"}},
		{"url is not a key", `{"hooks":{"route":{"tiers":["https://x"]}}}`, []string{"unknown backend", "https://x", "defined: frontier, jev, local"}},
		{"unknown backend", `{"hooks":{"route":{"tiers":["jev","nope"]}}}`, []string{"x.json: hooks.route: tiers[1]", `"nope"`}},
		{"bad mode", `{"hooks":{"route":{"mode":"auto"}}}`, []string{"hooks.route", `mode "auto"`}},
		{"floor range", `{"hooks":{"route":{"tiers":["jev"],"floors":[1.5]}}}`, []string{"floors[0]"}},
		{"too many floors", `{"hooks":{"route":{"tiers":["jev"],"floors":[0.5,0.5]}}}`, []string{"2 floors for 1 tiers"}},
		{"threshold range", `{"hooks":{"route":{"thresholds":{"hard":-1}}}}`, []string{"thresholds.hard"}},
		{"negative timeout", `{"hooks":{"route":{"timeout":"-2s"}}}`, []string{"negative"}},
		{"bad timeout", `{"hooks":{"route":{"timeout":"soon"}}}`, []string{"x.json"}},
		{"numeric timeout", `{"hooks":{"route":{"timeout":2}}}`, []string{"x.json"}},
		{"bad action", `{"hooks":{"permission":{"actions":{"auto":{"read":"yes"}}}}}`, []string{"actions.auto.read", `"yes"`}},
		{"syntax", "{\n\"hooks\": {\n  \"route\": {mode: \"on\"}}}", []string{"x.json:3"}},
		{"wrong type", "{\n\"hooks\": {\n  \"route\": {\"tiers\": \"jev\"}}}", []string{"x.json:3", "tiers"}},
		{"not an object", `[]`, []string{"x.json"}},
		{"truncated", "{\n\"hooks\": {", []string{"x.json:2", "unexpected end"}},
		{"empty", "  \n", []string{"x.json", "empty"}},
		{"unknown question key", "{\"hooks\": {\"permission\": {\"questions\": {\"intent\": {\n\"on\": true}}}}}", []string{"x.json:2", `unknown key "on"`, "hooks.permission.questions.intent", "enabled, floors"}},
		{"question floor range", `{"hooks":{"permission":{"questions":{"tier":{"floors":[2]}}}}}`, []string{"hooks.permission: questions.tier.floors[0]"}},
		{"too many question floors", `{"hooks":{"permission":{"tiers":["jev"],"questions":{"tier":{"floors":[0.5,0.5]}}}}}`, []string{"questions.tier: 2 floors for 1 tiers"}},
		{"enabled is a boolean", `{"hooks":{"permission":{"questions":{"intent":{"enabled":"yes"}}}}}`, []string{"x.json"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse("x.json", []byte(tc.json), backends)
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
	t.Run("no backends defined", func(t *testing.T) {
		_, err := Parse("x.json", []byte(`{"hooks":{"route":{"tiers":["jev"]}}}`), nil)
		if err == nil || !strings.Contains(err.Error(), "defines no decide.backends") {
			t.Errorf("%v", err)
		}
	})
	t.Run("free keys deeper down", func(t *testing.T) {
		if _, err := Parse("x.json", []byte(`{"hooks":{"route":{"thresholds":{"anything_goes":0.5},"actions":{"any":{"thing":"ask"}}}}}`), backends); err != nil {
			t.Error(err)
		}
	})
	t.Run("empty hooks", func(t *testing.T) {
		if _, err := Parse("x.json", []byte(`{}`), backends); err != nil {
			t.Error(err)
		}
	})
}

func TestLoadErrorsNameTheFile(t *testing.T) {
	home := t.TempDir()
	write(t, home, FileName, `{"hooks":{"route":{"tiers":["ghost"]}}}`)
	_, err := Load(LoadOptions{Home: home, Backends: backends})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(home, FileName)) || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("%v", err)
	}
	project := t.TempDir()
	write(t, project, ".larp/hooks.json", `{"hooks": {"typo": {}}}`)
	_, err = Load(LoadOptions{Project: project, Backends: backends})
	if err == nil || !strings.Contains(err.Error(), filepath.Join(project, ".larp", FileName)+":1") {
		t.Errorf("%v", err)
	}
	// A file that cannot be read at all. Windows has no such permission (chmod 0 only sets the
	// read-only attribute), and root reads anything.
	write(t, home, FileName, `{}`)
	if err := os.Chmod(filepath.Join(home, FileName), 0); err == nil && runtime.GOOS != "windows" {
		if _, err := Load(LoadOptions{Home: home, Backends: backends}); err == nil && os.Getuid() != 0 {
			t.Error("unreadable file loaded")
		}
	}
	// A directory where the file should be.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(LoadOptions{Home: dir, Backends: backends}); err == nil {
		t.Error("directory loaded as a file")
	}
}

func loadBoth(t *testing.T, user, project string) *Loaded {
	t.Helper()
	home, proj := t.TempDir(), t.TempDir()
	write(t, home, FileName, user)
	write(t, proj, ".larp/hooks.json", project)
	l, err := Load(LoadOptions{Home: home, Project: proj, Backends: backends})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestProjectMayOnlyTighten(t *testing.T) {
	t.Run("tightening is applied", func(t *testing.T) {
		l := loadBoth(t, userFile, `{"hooks":{"permission":{
			"mode": "shadow",
			"floors": [0.95],
			"thresholds": {"intent_mismatch": 0.5},
			"timeout": "1s",
			"actions": {"auto": {"external": "block", "read": "allow"}}}}}`)
		if len(l.Warnings) != 0 {
			t.Errorf("warnings %v", l.Warnings)
		}
		p := l.Policy.Hook(HookPermission)
		if p.Mode != ModeShadow || p.Floors[0] != 0.95 || p.Thresholds["intent_mismatch"] != 0.5 || p.Thresholds["flag"] != 0.6 ||
			p.Timeout != Duration(time.Second) || p.Actions["auto"]["external"] != ActionBlock || p.Actions["auto"]["read"] != ActionAllow ||
			p.Actions["auto"]["destructive"] != ActionAsk {
			t.Errorf("%+v", p)
		}
		if len(l.Files) != 2 {
			t.Errorf("files %v", l.Files)
		}
	})
	t.Run("loosening is ignored with a warning", func(t *testing.T) {
		l := loadBoth(t, userFile, `{"hooks":{"permission":{
			"floors": [0.1],
			"thresholds": {"intent_mismatch": 0.95, "brand_new": 0.2},
			"timeout": "30s",
			"actions": {"auto": {"destructive": "allow", "external": "allow", "exec": "allow"}}},
			"route": {"mode": "on"}}}`)
		if diff := cmp.Diff(loadBoth(t, userFile, `{}`).Policy.Hook(HookPermission), l.Policy.Hook(HookPermission)); diff != "" {
			t.Errorf("the user's permission policy changed (-user +merged):\n%s", diff)
		}
		if l.Policy.Hook(HookRoute).Mode != ModeOff {
			t.Errorf("route %+v", l.Policy.Hook(HookRoute))
		}
		got := strings.Join(l.Warnings, "\n")
		for _, want := range []string{
			"floors[0] 0.1 is lower than the user's 0.8",
			"thresholds.intent_mismatch 0.95 is higher than the user's 0.7",
			"thresholds.brand_new is not set in the user's policy",
			"timeout 30s is longer than the user's 2s",
			`actions.auto.destructive "allow" is looser than the user's "ask"`,
			`actions.auto.external "allow" is looser than the user's "ask"`,
			"actions.auto.exec is not set in the user's policy",
			`mode "on" is looser than the user's "off"`,
			"hooks.route",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("warnings lack %q:\n%s", want, got)
			}
		}
		for _, w := range l.Warnings {
			if !strings.Contains(w, ".larp") || !strings.HasSuffix(w, "ignored") {
				t.Errorf("warning %q", w)
			}
		}
		if !strings.Contains(l.Describe(), "# warning: ") {
			t.Error("describe omits warnings")
		}
	})
	t.Run("a project cannot change the tiers", func(t *testing.T) {
		l := loadBoth(t, userFile, `{"hooks":{"permission":{"tiers":["local"]},"escalate":{"tiers":["local"]}}}`)
		if got := l.Policy.Hook(HookPermission).Tiers; len(got) != 2 {
			t.Errorf("tiers %v", got)
		}
		if len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "hooks.permission") || !strings.Contains(l.Warnings[0], "tiers") {
			t.Errorf("warnings %v", l.Warnings)
		}
	})
	t.Run("floors may be added for tiers the user set, not beyond", func(t *testing.T) {
		user := `{"hooks":{"route":{"tiers":["jev","local","frontier"],"floors":[0.5]}}}`
		l := loadBoth(t, user, `{"hooks":{"route":{"floors":[0.6,0.7,0.9,0.9]}}}`)
		if got := l.Policy.Hook(HookRoute).Floors; len(got) != 3 || got[0] != 0.6 || got[1] != 0.7 || got[2] != 0.9 {
			t.Errorf("floors %v", got)
		}
		if len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "floors[3] has no tier") {
			t.Errorf("warnings %v", l.Warnings)
		}
	})
	t.Run("a project with no user file starts from the defaults", func(t *testing.T) {
		home, proj := t.TempDir(), t.TempDir()
		write(t, proj, ".larp/hooks.json", `{"hooks":{"route":{"mode":"off","timeout":"1s"},"evict":{"mode":"on"}}}`)
		l, err := Load(LoadOptions{Home: home, Project: proj, Backends: backends})
		if err != nil {
			t.Fatal(err)
		}
		if l.Policy.Hook(HookRoute).Mode != ModeOff || l.Policy.Hook(HookRoute).Timeout != Duration(time.Second) ||
			l.Policy.Hook(HookEvict).Mode != ModeShadow || len(l.Warnings) != 1 {
			t.Errorf("%+v %v", l.Policy.Hook(HookRoute), l.Warnings)
		}
	})
}

func TestDuration(t *testing.T) {
	var d Duration
	if err := json.Unmarshal([]byte(`"1500ms"`), &d); err != nil || time.Duration(d) != 1500*time.Millisecond {
		t.Errorf("%v %v", d, err)
	}
	out, err := json.Marshal(Duration(2 * time.Second))
	if err != nil || string(out) != `"2s"` {
		t.Errorf("%s %v", out, err)
	}
}

func TestUserFileMergesThresholdsAndActionsOverDefaults(t *testing.T) {
	// Two layers applied by hand: later values win key by key.
	p := Defaults()
	applyUser(&p, Policy{Hooks: map[Hook]HookPolicy{HookRoute: {
		Thresholds: map[string]float64{"a": 0.1, "b": 0.2}, Actions: map[string]map[string]Action{"m": {"x": ActionAsk}},
	}}})
	applyUser(&p, Policy{Hooks: map[Hook]HookPolicy{HookRoute: {
		Thresholds: map[string]float64{"b": 0.9}, Actions: map[string]map[string]Action{"m": {"y": ActionBlock}, "n": {"z": ActionAllow}},
	}}})
	r := p.Hook(HookRoute)
	if r.Thresholds["a"] != 0.1 || r.Thresholds["b"] != 0.9 || r.Actions["m"]["x"] != ActionAsk || r.Actions["m"]["y"] != ActionBlock || r.Actions["n"]["z"] != ActionAllow {
		t.Errorf("%+v", r)
	}
}

func TestQuestions(t *testing.T) {
	user := `{"hooks":{"permission":{"tiers":["jev","local"],"floors":[0.8],
		"questions":{"tier":{"floors":[0.6]},"intent":{"enabled":false}}}}}`
	t.Run("a user file sets them field by field", func(t *testing.T) {
		home := t.TempDir()
		write(t, home, FileName, user)
		write(t, home, "second.json", `{"hooks":{"permission":{"questions":{"intent":{"floors":[0.9]}}}}}`)
		l, err := Load(LoadOptions{Home: home, Backends: backends})
		if err != nil {
			t.Fatal(err)
		}
		p := l.Policy.Hook(HookPermission)
		applyUser(&l.Policy, mustParse(t, home, "second.json"))
		q := l.Policy.Hook(HookPermission).Questions["intent"]
		if q.Enabled == nil || *q.Enabled || len(q.Floors) != 1 || q.Floors[0] != 0.9 {
			t.Errorf("intent %+v: the second file's floors join the first file's enabled", q)
		}
		if p.Questions["intent"].Floors != nil {
			t.Error("merging changed the earlier policy's map")
		}
	})
	t.Run("accessors", func(t *testing.T) {
		p := mustParse(t, writeTo(t, user), FileName).Hooks[HookPermission]
		if got := p.FloorsFor("tier"); len(got) != 1 || got[0] != 0.6 {
			t.Errorf("tier floors %v", got)
		}
		if got := p.FloorsFor("intent"); len(got) != 1 || got[0] != 0.8 {
			t.Errorf("intent floors %v: the hook's", got)
		}
		if p.QuestionEnabled("intent", true) || !p.QuestionEnabled("other", true) || p.QuestionEnabled("other", false) {
			t.Error("QuestionEnabled")
		}
		if diff := cmp.Diff(map[string][]float64{"tier": {0.6}}, p.QuestionFloors()); diff != "" {
			t.Errorf("QuestionFloors (-want +got):\n%s", diff)
		}
		if (HookPolicy{}).QuestionFloors() != nil {
			t.Error("no questions, no floors")
		}
	})
	t.Run("a project may enable a question and raise its floors", func(t *testing.T) {
		l := loadBoth(t, user, `{"hooks":{"permission":{"questions":{
			"intent":{"enabled":true,"floors":[0.95]},
			"tier":{"floors":[0.7]}}}}}`)
		if len(l.Warnings) != 0 {
			t.Errorf("warnings %v", l.Warnings)
		}
		p := l.Policy.Hook(HookPermission)
		if !p.QuestionEnabled("intent", false) || p.FloorsFor("intent")[0] != 0.95 || p.FloorsFor("tier")[0] != 0.7 {
			t.Errorf("%+v", p.Questions)
		}
	})
	t.Run("a project may not disable a question or lower its floors", func(t *testing.T) {
		l := loadBoth(t, `{"hooks":{"permission":{"tiers":["jev","local"],"floors":[0.8],
			"questions":{"intent":{"enabled":true}}}}}`, `{"hooks":{"permission":{"questions":{
			"intent":{"enabled":false,"floors":[0.5,0.9]},
			"tier":{"floors":[0.9,0.1,0.2]}}}}}`)
		p := l.Policy.Hook(HookPermission)
		if !p.QuestionEnabled("intent", false) {
			t.Error("the project disabled intent")
		}
		// intent: 0.5 is below the hook's 0.8 and ignored; tier gets 0.9 at tier 0, and tier 1's
		// floor is added (the user had none there), while index 2 has no tier.
		if diff := cmp.Diff([]float64{0.8, 0.9}, p.FloorsFor("intent")); diff != "" {
			t.Errorf("intent floors (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]float64{0.9, 0.1}, p.FloorsFor("tier")); diff != "" {
			t.Errorf("tier floors (-want +got):\n%s", diff)
		}
		got := strings.Join(l.Warnings, "\n")
		for _, want := range []string{"questions.intent: a project cannot disable a question", "questions.intent.floors[0] 0.5 is lower than the user's 0.8", "questions.tier.floors[2] has no tier"} {
			if !strings.Contains(got, want) {
				t.Errorf("warnings lack %q:\n%s", want, got)
			}
		}
	})
	t.Run("question floors are counted against the resolved tiers", func(t *testing.T) {
		home := t.TempDir()
		write(t, home, FileName, `{"hooks":{"permission":{"questions":{"tier":{"floors":[0.5,0.5]}}}}}`)
		if _, err := Load(LoadOptions{Home: home, Backends: backends}); err == nil || !strings.Contains(err.Error(), "questions.tier: 2 floors for 0 tiers") {
			t.Errorf("%v", err)
		}
		if _, err := LoadFile(filepath.Join(home, FileName), backends); err == nil {
			t.Error("LoadFile: no error")
		}
	})
}

func writeTo(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, FileName, content)
	return dir
}

func mustParse(t *testing.T, dir, name string) Policy {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(name, data, backends)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
