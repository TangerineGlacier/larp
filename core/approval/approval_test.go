package approval

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func call(name, args string) contract.ToolCallInfo {
	return contract.ToolCallInfo{ToolCallID: "c1", ToolName: name, Args: json.RawMessage(args)}
}

func TestClassify(t *testing.T) {
	dir := t.TempDir()
	env, err := execenv.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.WriteFile(context.Background(), filepath.Join(dir, "exists.txt"), []byte("x"), contract.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("line\n", 250)
	bigJSON, _ := json.Marshal(big)
	cases := []struct {
		name   string
		call   contract.ToolCallInfo
		risk   Risk
		reason string
	}{
		{"read", call("read", `{"path":"a"}`), RiskNone, ""},
		{"grep", call("grep", `{"pattern":"x"}`), RiskNone, ""},
		{"plain bash", call("bash", `{"command":"go test ./..."}`), RiskChange, ""},
		{"rm", call("bash", `{"command":"rm -rf build"}`), RiskDestructive, "deletes files"},
		{"rm after &&", call("bash", `{"command":"cd x && rm a"}`), RiskDestructive, "deletes files"},
		{"sudo rm", call("bash", `{"command":"sudo rm /etc/x"}`), RiskDestructive, "deletes files"},
		{"word containing rm", call("bash", `{"command":"npm run format"}`), RiskChange, ""},
		{"find -delete", call("bash", `{"command":"find . -name '*.o' -delete"}`), RiskDestructive, "deletes files"},
		{"git reset", call("bash", `{"command":"git reset --hard HEAD~1"}`), RiskDestructive, "discards git"},
		{"git push force", call("bash", `{"command":"git push origin main --force"}`), RiskDestructive, "discards git"},
		{"git status", call("bash", `{"command":"git status"}`), RiskChange, ""},
		{"redirect", call("bash", `{"command":"echo hi > notes.txt"}`), RiskDestructive, "redirect"},
		{"append", call("bash", `{"command":"echo hi >> notes.txt"}`), RiskChange, ""},
		{"dev null", call("bash", `{"command":"make 2>&1 > /dev/null"}`), RiskChange, ""},
		{"stderr dup", call("bash", `{"command":"make 2>&1 | tail"}`), RiskChange, ""},
		{"drop table", call("bash", `{"command":"psql -c 'DROP TABLE users'"}`), RiskDestructive, "database"},
		{"new file", call("write", `{"path":"new.txt","content":"a\nb\n"}`), RiskChange, ""},
		{"overwrite", call("write", `{"path":"exists.txt","content":"a"}`), RiskDestructive, "overwrites"},
		{"large write", call("write", `{"path":"big.txt","content":`+string(bigJSON)+`}`), RiskLarge, "250 lines"},
		{"small edit", call("edit", `{"path":"a.go","edits":[{"oldText":"a","newText":"b"}]}`), RiskChange, ""},
		{"large edit", call("edit", `{"path":"a.go","edits":[{"oldText":"a","newText":`+string(bigJSON)+`}]}`), RiskLarge, "changes 250 lines"},
		{"unknown tool", call("deploy", `{"env":"prod"}`), RiskChange, ""},
		{"bad args", call("bash", `[1]`), RiskChange, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := Classify(context.Background(), env, c.call, 0)
			if a.Risk != c.risk || !strings.Contains(a.Reason, c.reason) {
				t.Errorf("Classify = %v %q, want %v %q", a.Risk, a.Reason, c.risk, c.reason)
			}
		})
	}

	a := Classify(context.Background(), nil, call("edit", `{"path":"a.go","edits":[{"oldText":"x\ny","newText":"z"},{"oldText":"p","newText":"q"}]}`), 0)
	if a.Summary != "edit a.go (2 replacements)" || a.Preview != "- x\n- y\n+ z\n\n- p\n+ q" {
		t.Errorf("edit summary %q preview %q", a.Summary, a.Preview)
	}
	a = Classify(context.Background(), nil, call("write", `{"path":"big.txt","content":`+string(bigJSON)+`}`), 1000)
	if a.Risk != RiskChange || !strings.HasSuffix(a.Preview, "… 210 more lines") {
		t.Errorf("write with a high threshold: %v, preview tail %q", a.Risk, a.Preview[len(a.Preview)-30:])
	}
	if RiskDestructive.String() != "destructive" || Risk(9).String() != "Risk(9)" {
		t.Error("Risk.String")
	}
}

func TestModes(t *testing.T) {
	for _, s := range []string{"ask", " Risky ", "OFF"} {
		if _, err := ParseMode(s); err != nil {
			t.Errorf("ParseMode(%q): %v", s, err)
		}
	}
	if _, err := ParseMode("sometimes"); err == nil {
		t.Error("unknown mode accepted")
	}
	if ModeAsk.Next() != ModeRisky || ModeOff.Next() != ModeAsk || Mode("x").Next() != ModeAsk {
		t.Error("Next does not cycle")
	}
	for _, m := range append(Modes, "x") {
		if m.Describe() == "" {
			t.Errorf("%q has no description", m)
		}
	}
	change, large := Assessment{Risk: RiskChange}, Assessment{Risk: RiskLarge}
	switch {
	case !Needs(ModeAsk, change), Needs(ModeRisky, change), !Needs(ModeRisky, large), Needs(ModeOff, large),
		Needs(ModeAsk, Assessment{Risk: RiskNone}):
		t.Error("Needs")
	}
}

func TestGateCheck(t *testing.T) {
	ctx := context.Background()
	var asked []Request
	answer := Answer{Decision: Deny}
	g := New(Options{Mode: ModeAsk, Ask: func(_ context.Context, r Request) (Answer, error) {
		asked = append(asked, r)
		return answer, nil
	}})
	if g.Name() != "approval" {
		t.Error("Name")
	}

	if d, _ := g.Check(ctx, call("read", `{"path":"a"}`)); d.Block || len(asked) != 0 {
		t.Fatal("a read was asked about or blocked")
	}
	d, err := g.Check(ctx, call("bash", `{"command":"ls"}`))
	if err != nil || !d.Block || !strings.Contains(d.Reason, "declined") || len(asked) != 1 {
		t.Fatalf("deny: %+v %v (asked %d)", d, err, len(asked))
	}
	if asked[0].Summary != "bash" || asked[0].Call.ToolName != "bash" {
		t.Errorf("request %+v", asked[0])
	}
	answer = Answer{Decision: Deny, Note: "use make instead"}
	if d, _ := g.Check(ctx, call("bash", `{"command":"ls"}`)); !strings.Contains(d.Reason, "use make instead") {
		t.Errorf("note not passed on: %q", d.Reason)
	}
	answer = Answer{Decision: Allow}
	if d, _ := g.Check(ctx, call("bash", `{"command":"ls"}`)); d.Block {
		t.Error("allowed call blocked")
	}

	// risky: a plain command runs without asking, a destructive one asks.
	g.SetMode(ModeRisky)
	n := len(asked)
	if d, _ := g.Check(ctx, call("bash", `{"command":"ls"}`)); d.Block || len(asked) != n {
		t.Error("risky mode asked about a plain command")
	}
	answer = Answer{Decision: AllowTool}
	if d, _ := g.Check(ctx, call("bash", `{"command":"rm x"}`)); d.Block || len(asked) != n+1 {
		t.Error("risky mode did not ask about rm")
	}
	// bash is now allowed for the session.
	if d, _ := g.Check(ctx, call("bash", `{"command":"rm y"}`)); d.Block || len(asked) != n+1 {
		t.Error("AllowTool not remembered")
	}
	if got := g.AllowedTools(); len(got) != 1 || got[0] != "bash" {
		t.Errorf("AllowedTools = %v", got)
	}
	g.ResetAllowed()
	if len(g.AllowedTools()) != 0 {
		t.Error("ResetAllowed")
	}

	g.SetMode(ModeOff)
	if d, _ := g.Check(ctx, call("bash", `{"command":"rm z"}`)); d.Block || len(asked) != n+1 {
		t.Error("off mode asked")
	}

	// An asker error (abort) blocks quietly.
	g = New(Options{Mode: ModeAsk, Ask: func(context.Context, Request) (Answer, error) { return Answer{}, errors.New("aborted") }})
	if d, err := g.Check(ctx, call("write", `{"path":"a","content":""}`)); err != nil || !d.Block || !strings.Contains(d.Reason, "aborted") {
		t.Errorf("asker error: %+v %v", d, err)
	}
	// Without an asker, nothing is blocked; the zero mode is off.
	if d, _ := New(Options{Mode: ModeAsk}).Check(ctx, call("bash", `{"command":"rm -rf /"}`)); d.Block {
		t.Error("gate without an asker blocked")
	}
	if New(Options{}).Mode() != ModeOff {
		t.Error("zero mode is not off")
	}
}

func TestPrompter(t *testing.T) {
	p := NewPrompter()
	ctx := context.Background()
	go func() {
		pend := <-p.Requests()
		if pend.Expired() {
			t.Error("fresh question expired")
		}
		pend.Respond(Answer{Decision: AllowTool})
		pend.Respond(Answer{Decision: Deny}) // ignored
	}()
	a, err := p.Ask(ctx, Request{Call: call("bash", `{}`)})
	if err != nil || a.Decision != AllowTool {
		t.Fatalf("Ask = %+v, %v", a, err)
	}

	// Cancelled while nobody listens.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Ask(cctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled before delivery: %v", err)
	}

	// Cancelled while the question is open.
	cctx, cancel = context.WithCancel(ctx)
	done := make(chan error)
	go func() {
		_, err := p.Ask(cctx, Request{})
		done <- err
	}()
	pend := <-p.Requests()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled while open: %v", err)
	}
	select {
	case <-pend.Done():
	case <-time.After(time.Second):
		t.Error("Done not closed")
	}
	if !pend.Expired() {
		t.Error("not expired after cancel")
	}
	pend.Respond(Answer{Decision: Allow}) // must not block
}

// TestGateInAgent runs the gate as an extension: a denied write is never executed, and the model
// sees the refusal.
func TestGateInAgent(t *testing.T) {
	dir := t.TempDir()
	env, err := execenv.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tool.NewRegistry(builtin.All(builtin.Options{})...)
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().ToolCall("write", `{"path":"out.txt","content":"hi"}`).Build(),
		larptest.Turn().Text("ok").Build(),
	)
	g := New(Options{Mode: ModeAsk, Ask: func(_ context.Context, r Request) (Answer, error) {
		return Answer{Decision: Deny}, nil
	}})
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Env: env, CWD: dir, Files: execenv.NewTracker(), Extensions: []contract.Extension{g}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	r, err := a.PromptText(context.Background(), "write it")
	if err != nil {
		t.Fatal(err)
	}
	res := r.Wait()
	if res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
	if st, _ := env.Stat(context.Background(), "out.txt"); st != nil {
		t.Error("denied write ran")
	}
	var refused bool
	for _, m := range a.Messages() {
		if tr, ok := m.(*contract.ToolResultMessage); ok && tr.IsError && strings.Contains(tr.Content.Text(), "declined") {
			refused = true
		}
	}
	if !refused {
		t.Error("the model was not told the call was declined")
	}
}

func TestExemptToolNeverAsks(t *testing.T) {
	asked := false
	g := New(Options{Mode: ModeAsk, Ask: func(context.Context, Request) (Answer, error) {
		asked = true
		return Answer{Decision: Deny}, nil
	}})
	g.Exempt("task")
	g.ResetAllowed()
	d, err := g.Check(context.Background(), contract.ToolCallInfo{ToolName: "task", Args: json.RawMessage(`{}`)})
	if err != nil || d.Block || asked {
		t.Fatalf("decision=%+v err=%v asked=%v", d, err, asked)
	}
}

func TestAllowAccessors(t *testing.T) {
	ask := func(context.Context, Request) (Answer, error) { return Answer{}, nil }
	g := New(Options{Mode: ModeAsk, Ask: ask})
	if g.Asker() == nil {
		t.Fatal("Asker should return the configured asker")
	}
	if New(Options{}).Asker() != nil {
		t.Fatal("a gate without an asker should return nil")
	}
	if g.Allowed("bash") {
		t.Fatal("bash should not be allowed yet")
	}
	g.Allow("bash")
	g.Exempt("task")
	if !g.Allowed("bash") || !g.Allowed("task") {
		t.Fatal("bash and task should be allowed")
	}
	g.ResetAllowed()
	if g.Allowed("bash") || !g.Allowed("task") {
		t.Fatal("reset should forget bash but keep the exemption for task")
	}
}

func TestClassifyBackgroundTools(t *testing.T) {
	start := Classify(context.Background(), nil, contract.ToolCallInfo{
		ToolName: "bg_start", Args: json.RawMessage(`{"command":"rm -rf build"}`),
	}, 0)
	if start.Risk != RiskDestructive || start.Summary != "bg_start" {
		t.Fatalf("bg_start = %+v", start)
	}
	plain := Classify(context.Background(), nil, contract.ToolCallInfo{
		ToolName: "bg_start", Args: json.RawMessage(`{"command":"npm run dev"}`),
	}, 0)
	if plain.Risk != RiskChange {
		t.Fatalf("plain bg_start = %+v", plain)
	}
	for _, name := range []string{"bg_output", "bg_list", "bg_kill"} {
		if a := Classify(context.Background(), nil, contract.ToolCallInfo{ToolName: name, Args: json.RawMessage(`{}`)}, 0); a.Risk != RiskNone {
			t.Fatalf("%s = %+v", name, a)
		}
	}
}