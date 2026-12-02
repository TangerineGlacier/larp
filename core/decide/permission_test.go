package decide

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/internal/bashparse"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

// callAPI is the part of contract.ExtensionAPI the decider writes through.
type callAPI struct {
	contract.ExtensionAPI
	entries []contract.SessionEntry
	events  []*contract.DecisionMade
	failAdd bool
}

func (a *callAPI) AppendEntry(_ context.Context, t string, data json.RawMessage) error {
	if a.failAdd {
		return errors.New("disk full")
	}
	a.entries = append(a.entries, &contract.CustomEntry{CustomType: t, Data: data})
	return nil
}
func (a *callAPI) EmitDecision(d *contract.DecisionMade) { a.events = append(a.events, d) }

// permissionLayer builds a decide.Layer whose permission hook asks mock.
func permissionLayer(t *testing.T, hp policy.HookPolicy, mock contract.Classifier) *Layer {
	t.Helper()
	if hp.Mode == "" {
		hp.Mode = policy.ModeOn
	}
	if hp.Tiers == nil {
		hp.Tiers = []string{"mock"}
	}
	return Extension(Options{
		Policy:      policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookPermission: hp}},
		Backends:    map[string]classify.BackendConfig{"mock": {Type: classify.TypeChat, Provider: "mock", Model: "mock"}},
		OpenBackend: func(classify.BackendConfig) (contract.Classifier, error) { return mock, nil },
	})
}

func bashCall(t *testing.T, cwd, cmd string, mode permission.Mode) (permission.Call, *callAPI) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"command": cmd})
	a := bashparse.Analyze(cmd, bashparse.WithCWD(cwd), bashparse.WithHome(filepath.Dir(cwd)))
	api := &callAPI{}
	return permission.Call{
		ToolCallInfo: contract.ToolCallInfo{ToolCallID: "call_1", ToolName: "bash", Args: args, Turn: 2, RunID: "run_1"},
		CWD:          cwd, Mode: mode, Bash: &a, API: api, UserMessages: []string{"please run the tests"},
	}, api
}

// intentOn enables the optional intent question.
var intentOn = map[string]policy.QuestionPolicy{"intent": {Enabled: ptr(true)}}

func ptr[T any](v T) *T { return &v }

func TestPermissionDeciderJudgesTheTier(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	tests := []struct {
		name       string
		hp         policy.HookPolicy
		tier       string
		confidence float64
		intent     float64
		action     permission.Action
		reason     string
	}{
		{"read is allowed", policy.HookPolicy{}, "read", 0.95, 0.9, permission.Allow, "auto: read, allowed; p=0.95"},
		{"edit is allowed", policy.HookPolicy{}, "edit", 0.9, 0.9, permission.Allow, "auto: edit, allowed; p=0.90"},
		{"exec is allowed", policy.HookPolicy{}, "exec", 0.9, 0.9, permission.Allow, "auto: exec, allowed; p=0.90"},
		{"external asks", policy.HookPolicy{}, "external", 0.71, 0.9, permission.Ask, "auto: external, asked; p=0.71"},
		{"destructive asks", policy.HookPolicy{}, "destructive", 0.99, 0.9, permission.Ask, "auto: destructive, asked; p=0.99"},
		{"a mismatch raises allow to ask", policy.HookPolicy{Questions: intentOn}, "exec", 0.9, 0.2, permission.Ask, "may not be what the user asked for (p=0.80)"},
		{"a mismatch below the threshold does not", policy.HookPolicy{Questions: intentOn}, "exec", 0.9, 0.4, permission.Allow, "auto: exec, allowed; p=0.90"},
		{"a mismatch cannot lower an ask", policy.HookPolicy{Questions: intentOn}, "external", 0.9, 0.05, permission.Ask, "auto: external, asked; p=0.90"},
		{"the mismatch threshold is the policy's", policy.HookPolicy{Questions: intentOn, Thresholds: map[string]float64{"intent_mismatch": 0.95}}, "exec", 0.9, 0.2, permission.Allow, "auto: exec, allowed; p=0.90"},
		{"low confidence is one tier riskier", policy.HookPolicy{Floors: []float64{0.8}}, "exec", 0.5, 0.9, permission.Ask, "auto: external, asked; p=0.50; not sure about exec (p=0.50 < 0.80), treated as external"},
		{"low confidence read becomes exec", policy.HookPolicy{Floors: []float64{0.8}}, "read", 0.5, 0.9, permission.Allow, "auto: edit, allowed; p=0.50; not sure about read (p=0.50 < 0.80), treated as edit"},
		{"destructive cannot get riskier", policy.HookPolicy{Floors: []float64{0.8}}, "destructive", 0.5, 0.9, permission.Ask, "auto: destructive, asked; p=0.50"},
		{"an unsure answer from a tier with no floor asks", policy.HookPolicy{}, "read", 0.66, 0.9, permission.Ask, "auto: read, asked; p=0.66; only p=0.66 sure it is read (below 0.70), so asked"},
		{"allow_floor is the policy's", policy.HookPolicy{Thresholds: map[string]float64{"allow_floor": 0.5}}, "read", 0.66, 0.9, permission.Allow, "auto: read, allowed; p=0.66"},
		{"allow_floor 0 turns it off", policy.HookPolicy{Thresholds: map[string]float64{"allow_floor": 0}}, "read", 0.2, 0.9, permission.Allow, "auto: read, allowed; p=0.20"},
		{"confidence at the floor is enough", policy.HookPolicy{Floors: []float64{0.8}}, "exec", 0.8, 0.9, permission.Allow, "auto: exec, allowed; p=0.80"},
		{"a question's floors replace the hook's", policy.HookPolicy{Floors: []float64{0.8}, Questions: map[string]policy.QuestionPolicy{"tier": {Floors: []float64{0.5}}}}, "exec", 0.6, 0.9, permission.Allow, "auto: exec, allowed; p=0.60"},
		{"intent is off by default: a mismatch is not asked about", policy.HookPolicy{}, "exec", 0.9, 0.05, permission.Allow, "auto: exec, allowed; p=0.90"},
		{
			"the policy maps tiers to actions",
			policy.HookPolicy{Actions: map[string]map[string]policy.Action{"auto": {"external": "block", "exec": "ask"}}},
			"external", 0.9, 0.9, permission.Block, "auto: external, blocked; p=0.90",
		},
		{"a mapped ask", policy.HookPolicy{Actions: map[string]map[string]policy.Action{"auto": {"exec": "ask"}}}, "exec", 0.9, 0.9, permission.Ask, "auto: exec, asked; p=0.90"},
		{"a loosened tier", policy.HookPolicy{Actions: map[string]map[string]policy.Action{"auto": {"external": "allow"}}}, "external", 0.9, 0.9, permission.Allow, "auto: external, allowed; p=0.90"},
		{"actions for another mode are not used", policy.HookPolicy{Actions: map[string]map[string]policy.Action{"ask": {"external": "allow"}}}, "external", 0.9, 0.9, permission.Ask, "asked"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mock := larptest.NewMockClassifier().Choice("tier", tc.tier, tc.confidence).Bool("intent", tc.intent)
			d := permissionLayer(t, tc.hp, mock).PermissionDecider()
			c, api := bashCall(t, cwd, "make all", permission.ModeAuto)
			v, err := d.Decide(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if v.Action != tc.action || !strings.Contains(v.Reason, tc.reason) {
				t.Errorf("verdict %+v, want action %v and a reason containing %q", v, tc.action, tc.reason)
			}
			if len(api.events) != 1 || api.events[0].Action != map[permission.Action]string{permission.Allow: "allow", permission.Ask: "ask", permission.Block: "block"}[tc.action] || !api.events[0].Acted {
				t.Errorf("events %+v", api.events)
			}
		})
	}
}

func TestPermissionDeciderTreatsOutsidePathsAsExternal(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	tests := []struct {
		name, tier string
		outside    []string
		hp         policy.HookPolicy
		action     permission.Action
		reason     string
	}{
		{
			"a read outside is external", "read",
			[]string{"/etc/passwd"},
			policy.HookPolicy{},
			permission.Ask,
			"auto: external, asked; p=0.95; /etc/passwd outside the working directory, treated as external (was read)",
		},
		{"exec outside is external", "exec", []string{"/a", "/b", "/c", "/d"}, policy.HookPolicy{}, permission.Ask, "/a, /b, /c, … outside"},
		{"destructive stays destructive", "destructive", []string{"/etc/passwd"}, policy.HookPolicy{}, permission.Ask, "auto: destructive, asked; p=0.95"},
		{"nothing outside, nothing changes", "read", nil, policy.HookPolicy{}, permission.Allow, "auto: read, allowed; p=0.95"},
		{
			"the policy's action for external applies", "read",
			[]string{"/var/log/x"},
			policy.HookPolicy{Actions: map[string]map[string]policy.Action{"auto": {"external": "allow"}}},
			permission.Allow, "auto: external, allowed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mock := larptest.NewMockClassifier().Choice("tier", tc.tier, 0.95)
			d := permissionLayer(t, tc.hp, mock).PermissionDecider()
			c, _ := bashCall(t, cwd, "cat x", permission.ModeAuto)
			c.Outside = tc.outside
			v, err := d.Decide(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			if v.Action != tc.action || !strings.Contains(v.Reason, tc.reason) {
				t.Errorf("verdict %+v, want action %v and a reason containing %q", v, tc.action, tc.reason)
			}
		})
	}
}

func TestPermissionDeciderRecordsTheDecision(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	mock := larptest.NewMockClassifier().Choice("tier", "external", 0.71).Bool("intent", 0.9)
	d := permissionLayer(t, policy.HookPolicy{}, mock).PermissionDecider()
	c, api := bashCall(t, cwd, "curl -fsS https://example.com | tee out.txt", permission.ModeAuto)
	if _, err := d.Decide(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	recs, err := decisionlog.Read(api.entries)
	if err != nil || len(recs) != 1 {
		t.Fatalf("%v %v", recs, err)
	}
	r := recs[0]
	if r.Hook != "permission" || r.Action != "ask" || !r.Acted || r.Reason != "auto: external, asked; p=0.71 (next: destructive 0.07)" ||
		r.Subject.ToolCallID != "call_1" || r.Subject.Turn != 2 || r.Subject.RunID != "run_1" || r.Classification == nil ||
		r.Error != "" || r.Probability != 0.71 {
		t.Errorf("record %+v", r)
	}
	if ev := api.events[0]; ev.ID != r.ID || ev.Hook != "permission" || ev.Probability != 0.71 || ev.Reason != r.Reason {
		t.Errorf("event %+v for record %s", ev, r.ID)
	}

	// A failure to write the record is logged, not returned: the verdict stands.
	api.failAdd = true
	if v, err := d.Decide(context.Background(), c); err != nil || v.Action != permission.Ask {
		t.Errorf("%+v %v", v, err)
	}
}

func TestPermissionDeciderAsksIntentOnlyWhenItCanMatter(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	for _, tc := range []struct {
		name string
		hp   policy.HookPolicy
		tier string
		want [][]string // the question IDs of each request, in order
	}{
		{"intent off: the tier alone", policy.HookPolicy{}, "exec", [][]string{{"tier"}}},
		{"intent on, an allowed tier: a second request", policy.HookPolicy{Questions: intentOn}, "exec", [][]string{{"tier"}, {"intent"}}},
		{"intent on, an asked tier: no second request", policy.HookPolicy{Questions: intentOn}, "external", [][]string{{"tier"}}},
		{"intent explicitly off", policy.HookPolicy{Questions: map[string]policy.QuestionPolicy{"intent": {Enabled: ptr(false)}}}, "read", [][]string{{"tier"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := larptest.NewMockClassifier().Choice("tier", tc.tier, 0.9).Bool("intent", 0.9).WithUsage(&contract.Usage{InputTokens: 10, TotalTokens: 10})
			d := permissionLayer(t, tc.hp, mock).PermissionDecider()
			c, api := bashCall(t, cwd, "make", permission.ModeAuto)
			if _, err := d.Decide(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			var got [][]string
			for _, r := range mock.Requests() {
				got = append(got, slices.Sorted(maps.Keys(r.Questions)))
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("requests (-want +got):\n%s", diff)
			}
			// One decision record holds every answer, with the usage of every request.
			recs, err := decisionlog.Read(api.entries)
			if err != nil || len(recs) != 1 || len(recs[0].Classification.Answers) != len(tc.want) ||
				recs[0].Classification.Usage == nil || recs[0].Classification.Usage.TotalTokens != int64(10*len(tc.want)) {
				t.Errorf("records %+v %v", recs, err)
			}
		})
	}
}

func TestPermissionDeciderAsksAboutWhatTheCallDoes(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	mock := larptest.NewMockClassifier().Choice("tier", "exec", 0.9).Bool("intent", 0.9)
	d := permissionLayer(t, policy.HookPolicy{Questions: intentOn}, mock).PermissionDecider()
	c, _ := bashCall(t, cwd, "cd sub && sudo rm -rf build > /etc/log", permission.ModeAuto)
	if _, err := d.Decide(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	reqs := mock.Requests()
	if len(reqs) != 2 || string(reqs[0].State) != string(reqs[1].State) {
		t.Fatalf("%d requests: the tier, then intent, about the same state", len(reqs))
	}
	tier, ok := reqs[0].Questions["tier"].(*contract.ChoiceQuestion)
	if !ok || len(reqs[0].Questions) != 1 {
		t.Fatalf("questions %+v", reqs[0].Questions)
	}
	q := reqs[1].Questions
	var keys []string
	for k := range tier.Criteria {
		keys = append(keys, k)
	}
	if len(keys) != 5 {
		t.Errorf("tiers %v", keys)
	}
	for _, k := range []string{"read", "edit", "exec", "external", "destructive"} {
		if tier.Criteria[k] == "" {
			t.Errorf("no criterion for %s", k)
		}
	}
	if _, ok := q["intent"].(*contract.BoolQuestion); !ok {
		t.Errorf("intent is %T", q["intent"])
	}

	var st struct {
		Tool             string
		Arguments        json.RawMessage
		WorkingDirectory string
		Command          struct {
			Unanalysable bool
			Commands     []struct {
				Name   string
				Args   []string
				Sudo   bool
				RunsIn string
				Paths  []struct {
					Path                   string
					InsideWorkingDirectory bool
				}
				Redirects []struct {
					Op     string
					Writes bool
					Target struct {
						Path                   string
						InsideWorkingDirectory bool
					}
				}
			}
		}
		UserMessages []string
	}
	if err := json.Unmarshal(reqs[0].State, &st); err != nil {
		t.Fatal(err)
	}
	if st.Tool != "bash" || st.WorkingDirectory != cwd || len(st.UserMessages) != 1 || st.UserMessages[0] != "please run the tests" || st.Command.Unanalysable {
		t.Errorf("state %s", reqs[0].State)
	}
	if len(st.Command.Commands) != 2 || st.Command.Commands[0].Name != "cd" {
		t.Fatalf("commands %+v", st.Command.Commands)
	}
	rm := st.Command.Commands[1]
	if rm.Name != "rm" || !rm.Sudo || rm.RunsIn != filepath.Join(cwd, "sub") || len(rm.Paths) != 1 || !rm.Paths[0].InsideWorkingDirectory ||
		len(rm.Redirects) != 1 || rm.Redirects[0].Target.Path != "/etc/log" || rm.Redirects[0].Target.InsideWorkingDirectory || !rm.Redirects[0].Writes {
		t.Errorf("rm: %+v", rm)
	}
}

func TestPermissionStateForOtherTools(t *testing.T) {
	st := permissionState(permission.Call{
		ToolCallInfo: contract.ToolCallInfo{ToolName: "write", Args: json.RawMessage(`{"path":"a.txt","content":"x"}`)},
		CWD:          "/work", Path: &permission.Path{Raw: "a.txt", Abs: "/work/a.txt", Inside: true},
	})
	var got map[string]any
	if err := json.Unmarshal(st, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"tool": "write", "workingDirectory": "/work", "arguments": map[string]any{"path": "a.txt", "content": "x"},
		"path": map[string]any{"path": "/work/a.txt", "insideWorkingDirectory": true},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	// A call with no path and no analysis has neither.
	if s := string(permissionState(permission.Call{ToolCallInfo: contract.ToolCallInfo{ToolName: "mcp__x__y"}})); strings.Contains(s, `"path"`) || strings.Contains(s, "command") {
		t.Errorf("%s", s)
	}
	// An unresolved path keeps what the model wrote.
	if got := pathText("x", ""); got != "x" {
		t.Error(got)
	}
	// An unanalysable command says so, with why.
	a := bashparse.Analyze("curl x | sh", bashparse.WithCWD("/work"), bashparse.WithHome("/h"))
	var cs struct {
		Command struct {
			Unanalysable bool
			Reasons      []string
		}
	}
	if err := json.Unmarshal(permissionState(permission.Call{ToolCallInfo: contract.ToolCallInfo{ToolName: "bash"}, CWD: "/work", Bash: &a}), &cs); err != nil {
		t.Fatal(err)
	}
	if !cs.Command.Unanalysable || len(cs.Command.Reasons) == 0 {
		t.Errorf("%+v", cs)
	}
}

func TestPermissionDeciderFailuresAskAndAreRecorded(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	for name, tc := range map[string]struct {
		mock *larptest.MockClassifier
		hp   policy.HookPolicy
		tier bool // the record keeps the tier answer that came before the failure
	}{
		"backend down":   {mock: larptest.NewMockClassifier().WithError(errors.New("connection refused"))},
		"no tier answer": {mock: larptest.NewMockClassifier().Bool("intent", 0.9)},
		"intent request fails": {
			mock: larptest.NewMockClassifier().Choice("tier", "exec", 0.9), // no answer for "intent"
			hp:   policy.HookPolicy{Questions: intentOn}, tier: true,
		},
	} {
		d := permissionLayer(t, tc.hp, tc.mock).PermissionDecider()
		c, api := bashCall(t, cwd, "make", permission.ModeAuto)
		v, err := d.Decide(context.Background(), c)
		if err == nil || v.Action != permission.Ask {
			t.Errorf("%s: %+v %v", name, v, err)
		}
		recs, rerr := decisionlog.Read(api.entries)
		if rerr != nil || len(recs) != 1 || recs[0].Error == "" || recs[0].Acted || recs[0].Action != "ask" || (recs[0].Classification != nil) != tc.tier {
			t.Errorf("%s: record %+v %v", name, recs, rerr)
		}
		if len(api.events) != 1 || api.events[0].Error == "" || api.events[0].Acted {
			t.Errorf("%s: events %+v", name, api.events)
		}
	}
}

func TestPermissionDeciderHandlesAnswerLessResults(t *testing.T) {
	// A result without the tier answer must not allow anything.
	d := &permissionDecider{hp: policy.HookPolicy{Mode: policy.ModeOn, Questions: intentOn}}
	j := d.judgeTier(&contract.ClassifyResult{Answers: contract.Answers{}})
	if v := j.verdict(); v.Action != permission.Ask || j.action != policy.ActionAsk || !strings.Contains(v.Reason, "did not answer the tier") {
		t.Errorf("%+v %+v", j, v)
	}
	// Nor a result without the intent answer, once intent is asked.
	j = d.judgeTier(&contract.ClassifyResult{Answers: contract.Answers{"tier": &contract.ChoiceAnswer{Choice: "read", Confidence: 1, Probabilities: map[string]float64{"read": 1}}}})
	if j.action != policy.ActionAllow {
		t.Fatalf("%+v", j)
	}
	d.judgeIntent(&j, &contract.ClassifyResult{Answers: contract.Answers{}})
	if v := j.verdict(); v.Action != permission.Ask || !strings.Contains(v.Reason, "did not answer the intent") {
		t.Errorf("%+v", v)
	}
}

func TestPermissionDeciderActsOnlyInModeOn(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "proj")
	mock := larptest.NewMockClassifier().Choice("tier", "read", 0.95).Bool("intent", 0.9)

	on := permissionLayer(t, policy.HookPolicy{Mode: policy.ModeOn}, mock).PermissionDecider()
	shadow := permissionLayer(t, policy.HookPolicy{Mode: policy.ModeShadow}, mock).PermissionDecider()
	if !on.Acts() || shadow.Acts() {
		t.Fatal("Acts")
	}
	// A record says Acted only when the hook acts and the permission mode is auto.
	for _, tc := range []struct {
		d    permission.Decider
		mode permission.Mode
		want bool
	}{{on, permission.ModeAuto, true}, {on, permission.ModeAsk, false}, {shadow, permission.ModeAuto, false}, {shadow, permission.ModeAsk, false}} {
		c, api := bashCall(t, cwd, "make", tc.mode)
		if _, err := tc.d.Decide(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		if api.events[0].Acted != tc.want {
			t.Errorf("acts=%v mode=%s: acted=%v, want %v", tc.d.Acts(), tc.mode, api.events[0].Acted, tc.want)
		}
	}
}

func TestNoDeciderWithoutAnActiveHook(t *testing.T) {
	mock := larptest.NewMockClassifier()
	if d := permissionLayer(t, policy.HookPolicy{Mode: policy.ModeOff}, mock).PermissionDecider(); d != nil {
		t.Error("an off hook has a decider")
	}
	l := Extension(Options{Policy: policy.Policy{Hooks: map[policy.Hook]policy.HookPolicy{policy.HookPermission: {Mode: policy.ModeOn}}}}) // no tiers
	if d := l.PermissionDecider(); d != nil {
		t.Error("a hook with no backend has a decider")
	}
	if d := Extension(Options{}).PermissionDecider(); d != nil {
		t.Error("no policy has a decider")
	}
}

func TestRiskier(t *testing.T) {
	for tier, want := range map[string]string{"read": "edit", "edit": "exec", "exec": "external", "external": "destructive", "destructive": "destructive", "unknown": "unknown"} {
		if got := riskier(tier); got != want {
			t.Errorf("riskier(%s) = %s, want %s", tier, got, want)
		}
	}
}

// --- through an agent -----------------------------------------------------------------------

func recordingBash(ran *[]string) contract.Tool {
	type params struct {
		Command string `json:"command"`
	}
	spec := contract.ToolSpec{Name: "bash", Description: "Run a command.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)}
	return tool.New(spec, func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
		*ran = append(*ran, p.Command)
		return tool.Text("ran"), nil
	})
}

// runAuto runs an agent with the permission layer in mode and the permission hook in hookMode, on
// a classifier that calls everything external, and returns what ran and the events.
func runAuto(t *testing.T, mode permission.Mode, hookMode policy.Mode, commands ...string) (ran []string, events []contract.Event, sess contract.Session, mock *larptest.MockClassifier) {
	t.Helper()
	mock = larptest.NewMockClassifier().Choice("tier", "external", 0.9).Bool("intent", 0.9)
	layer := permissionLayer(t, policy.HookPolicy{Mode: hookMode}, mock)
	perms, err := permission.New(permission.Options{Config: permission.Config{Mode: mode}, Auto: layer.PermissionDecider()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := session.NewMemory(session.Options{})
	sess, err = store.Create(context.Background(), contract.CreateOptions{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tool.NewRegistry(recordingBash(&ran))
	if err != nil {
		t.Fatal(err)
	}
	turn := larptest.Turn()
	for _, c := range commands {
		b, _ := json.Marshal(map[string]string{"command": c})
		turn = turn.ToolCall("bash", string(b))
	}
	a, err := agent.New(agent.Options{
		Provider: larptest.NewMockProvider(turn.Build(), larptest.Turn().Text("done").Build()),
		Tools:    reg, Session: sess, CWD: dir, Extensions: []contract.Extension{perms, layer},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "please deploy")
	if err != nil {
		t.Fatal(err)
	}
	for e := range r.Events() {
		events = append(events, e)
	}
	r.Wait()
	return ran, events, sess, mock
}

func TestAutoModeInAnAgent(t *testing.T) {
	// The classifier calls everything external; external asks, and nobody can be asked here, so
	// the call is refused. A call that a rule settles never reaches the classifier.
	ran, events, sess, mock := runAuto(t, permission.ModeAuto, policy.ModeOn, "ls", "make build", "rm -rf /")
	if len(ran) != 1 || ran[0] != "ls" {
		t.Errorf("ran %q", ran)
	}
	if mock.Calls() != 1 { // "make build" only: ls is read-only, rm -rf / is refused by a hard deny rule
		t.Errorf("the classifier was asked %d times, want 1", mock.Calls())
	}
	var decisions []*contract.DecisionMade
	for _, e := range events {
		if d, ok := e.(*contract.DecisionMade); ok {
			decisions = append(decisions, d)
		}
	}
	if len(decisions) != 1 || decisions[0].Hook != "permission" || decisions[0].Action != "ask" || !decisions[0].Acted ||
		decisions[0].Reason != "auto: external, asked; p=0.90" {
		t.Errorf("decision events %+v", decisions)
	}
	recs, err := decisionlog.Read(sess.Entries())
	if err != nil || len(recs) != 1 || recs[0].Subject.ToolCallID == "" {
		t.Errorf("records %+v %v", recs, err)
	}
	// What the classifier saw: the user's message, not anything else.
	var st struct{ UserMessages []string }
	if err := json.Unmarshal(mock.Requests()[0].State, &st); err != nil || len(st.UserMessages) != 1 || st.UserMessages[0] != "please deploy" {
		t.Errorf("%s %v", mock.Requests()[0].State, err)
	}
}

func TestShadowPermissionHookInAnAgent(t *testing.T) {
	// In ask mode the permission layer acts; the shadow hook only logs what auto mode would have done.
	ran, events, sess, mock := runAuto(t, permission.ModeAsk, policy.ModeShadow, "ls", "make build")
	if len(ran) != 1 || ran[0] != "ls" || mock.Calls() != 1 {
		t.Errorf("ran %q, %d classifications", ran, mock.Calls())
	}
	recs, err := decisionlog.Read(sess.Entries())
	if err != nil || len(recs) != 1 || recs[0].Acted || recs[0].Action != "ask" {
		t.Errorf("records %+v %v", recs, err)
	}
	for _, e := range events {
		if d, ok := e.(*contract.DecisionMade); ok && d.Acted {
			t.Errorf("a shadow hook acted: %+v", d)
		}
	}

	// In auto mode with the hook in shadow the call is still decided by the mode: asked.
	ran, _, _, mock = runAuto(t, permission.ModeAuto, policy.ModeShadow, "make build")
	if len(ran) != 0 || mock.Calls() != 1 {
		t.Errorf("ran %q, %d classifications", ran, mock.Calls())
	}
	// With the hook on and the mode ask there is nothing to classify.
	_, _, _, mock = runAuto(t, permission.ModeAsk, policy.ModeOn, "make build")
	if mock.Calls() != 0 {
		t.Errorf("%d classifications in ask mode with the hook on", mock.Calls())
	}
}

// The reason an asked call carries names the next most probable tier, so the person can see how close
// the call was to the other side (ISSUES.md #8); small probabilities are left out.
func TestRunnerUpOf(t *testing.T) {
	for name, tc := range map[string]struct {
		probs map[string]float64
		want  string
	}{
		"the second tier":    {map[string]float64{"external": 0.75, "read": 0.24, "edit": 0.01}, "read 0.24"},
		"under five percent": {map[string]float64{"external": 0.97, "read": 0.03}, ""},
		"no other tier":      {map[string]float64{"external": 1}, ""},
		"none given":         {nil, ""},
		"a tie is by name":   {map[string]float64{"external": 0.5, "read": 0.25, "edit": 0.25}, "edit 0.25"},
	} {
		if got := runnerUpOf(&contract.ChoiceAnswer{Choice: "external", Probabilities: tc.probs}); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	d := judgement{tier: "external", action: policy.ActionAsk, confidence: 0.75, runnerUp: "read 0.24"}
	d.finish()
	if d.reason != "auto: external, asked; p=0.75 (next: read 0.24)" {
		t.Errorf("reason %q", d.reason)
	}
	d = judgement{tier: "read", action: policy.ActionAllow, confidence: 0.9, runnerUp: "edit 0.08"}
	d.finish()
	if d.reason != "auto: read, allowed; p=0.90" {
		t.Errorf("an allow names no runner-up: %q", d.reason)
	}
}
