package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
)

// fakeServer is an OpenAI-compatible server: GET /v1/models lists tiny, big and an embedding
// model; a chat request gets reply. It records the Authorization header of each request.
type fakeServer struct {
	*httptest.Server
	mu   sync.Mutex
	auth []string
}

func newFakeServer(t *testing.T, reply string) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.URL.Path+" "+r.Header.Get("Authorization"))
		f.mu.Unlock()
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"object":"list","data":[{"id":"tiny"},{"id":"big"},{"id":"text-embedding-3"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"tiny\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q}}]}\n\n", reply)
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"tiny\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auth...)
}

// typeInto types s into whatever has the keyboard, one key at a time.
func typeInto(m *tuiModel, s string) {
	for _, r := range s {
		m.Update(press(string(r)))
	}
}

// TestProvidersView (TUI-033, TUI-034): a provider is added, edited and removed from /providers,
// without editing settings.json, and its models are usable at once. The model is optional (empty:
// every model the server lists, chosen in /model), and the options after it keep larp's defaults
// when left empty.
func TestProvidersView(t *testing.T) {
	defer verifyNoLeaks(t)
	defer func() { bifrostx.Default().Close() }() // before the leak check: the Bifrost this test started
	noKeys(t)
	srv := newFakeServer(t, "hello from my proxy")
	defer srv.Close() // before the leak check, which t.Cleanup would follow
	home := t.TempDir()
	rt, err := app.Open(context.Background(), app.Config{
		Home: home, CWD: t.TempDir(), NoSession: true, Interactive: true, PermissionMode: string(permission.ModeOff),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	answer := func(v string) { // types an answer and presses enter
		t.Helper()
		m.providerForm.input.SetValue(v)
		m.Update(press("enter"))
	}

	// The list: "add a provider" first.
	submit(m, "/providers")
	if m.picker == nil || m.picker.kind != pickProviders || m.picker.all[0].value != "+add" {
		t.Fatalf("/providers: %+v", m.picker)
	}
	m.Update(press("enter"))
	if m.providerForm == nil || m.providerForm.step != stepName {
		t.Fatal("add did not open the form")
	}

	// Name and URL are checked as they are entered.
	typeInto(m, "openai")
	m.Update(press("enter"))
	if !strings.Contains(m.providerForm.err, "built in") {
		t.Errorf("a built-in name: %q", m.providerForm.err)
	}
	answer("my-proxy")
	if m.providerForm.step != stepURL || m.providerForm.name != "my-proxy" {
		t.Fatalf("after the name: step %d, err %q", m.providerForm.step, m.providerForm.err)
	}
	typeInto(m, strings.TrimPrefix(srv.URL, "http://")+"/v1") // no scheme
	m.Update(press("enter"))
	if f := m.providerForm; f.step != stepNeedsKey || f.baseURL != srv.URL+"/v1" || !f.keyless {
		t.Fatalf("after the URL: %+v", f)
	}
	if view := plain(m.View().Content); !strings.Contains(view, "Does it need an API key? [y/N]") {
		t.Errorf("the key question:\n%s", view)
	}
	m.Update(press("y"))
	m.Update(press("enter"))
	if !strings.Contains(m.providerForm.err, "paste the key") {
		t.Errorf("an empty key: %q", m.providerForm.err)
	}
	m.Update(tea.PasteMsg{Content: "sk-test-key"})
	if strings.Contains(plain(m.View().Content), "sk-test-key") {
		t.Error("the key is shown in clear")
	}

	// The model: the server is asked in the background; enter before its list comes waits for it.
	_, listing := m.Update(press("enter"))
	if m.providerForm.step != stepModel || listing == nil {
		t.Fatalf("after the key: step %d", m.providerForm.step)
	}
	m.Update(press("enter")) // empty, before the list came
	if !m.providerForm.waiting || !strings.Contains(plain(m.View().Content), "Waiting for the server's list") {
		t.Fatal("an empty model did not wait for the list")
	}
	for _, msg := range runBatch(listing) {
		m.Update(msg)
	}
	f := m.providerForm
	if f.step != stepOption || strings.Join(f.ids, ",") != "big,tiny" || f.typed {
		t.Fatalf("an empty model: %+v", f)
	}
	if reqs := srv.requests(); len(reqs) != 1 || reqs[0] != "/v1/models Bearer sk-test-key" {
		t.Errorf("listing sent %q", reqs)
	}

	// Options: checked; an empty answer keeps the default.
	if view := plain(m.View().Content); !strings.Contains(view, "Options for 2 models (1 of 5)") || !strings.Contains(view, "context window") {
		t.Errorf("first option:\n%s", view)
	}
	answer("lots")
	if !strings.Contains(m.providerForm.err, "not a token count") {
		t.Errorf("a bad window: %q", m.providerForm.err)
	}
	answer("32k")
	answer("40k")
	if !strings.Contains(m.providerForm.err, "does not fit the context window") {
		t.Errorf("an output limit over the window: %q", m.providerForm.err)
	}
	answer("")      // output limit: the default
	answer("maybe") // reasoning
	if !strings.Contains(m.providerForm.err, "answer y or n") {
		t.Errorf("a bad yes/no: %q", m.providerForm.err)
	}
	answer("y")
	answer("") // images: the default
	answer("") // key variable: the default
	if m.providerForm != nil {
		t.Fatalf("not saved: %q", m.providerForm.err)
	}
	st, _ := settings.Load(home)
	p := st.Providers["my-proxy"]
	if p.BaseURL != srv.URL+"/v1" || p.Keyless || p.APIKeyEnv != "" || len(p.Models) != 2 {
		t.Fatalf("settings.json: %+v", p)
	}
	for _, mo := range p.Models {
		if mo.ContextWindow != 32000 || mo.MaxTokens != 0 || !mo.Reasoning || mo.Images {
			t.Errorf("model %+v", mo)
		}
	}
	if !strings.Contains(transcript(m), "Added provider my-proxy") {
		t.Error("no confirmation")
	}

	// No model was named: /model opens on its models. Choosing one and asking works, with the
	// stored key and the options.
	if m.picker == nil || m.picker.kind != pickModel || !strings.Contains(plain(m.picker.view()), "my-proxy") {
		t.Fatal("the new provider's models were not offered")
	}
	m.Update(press("enter"))
	info := rt.Agent().Provider().Info()
	if info.Provider != "my-proxy" || info.ContextWindow != 32000 || info.MaxOutputTokens != 8000 || !info.SupportsThinking {
		t.Fatalf("switched to %+v", info)
	}
	submit(m, "hi")
	drainRun(t, m)
	if !strings.Contains(plain(m.View().Content), "hello from my proxy") {
		t.Errorf("no reply:\n%s", plain(m.View().Content))
	}
	if reqs := srv.requests(); reqs[len(reqs)-1] != "/v1/chat/completions Bearer sk-test-key" {
		t.Errorf("chat sent %q", reqs[len(reqs)-1])
	}

	// A model named: it is used at once, no picker.
	submit(m, "/providers")
	m.Update(press("enter"))
	answer("named")
	answer(srv.URL)
	m.Update(press("y"))
	m.Update(tea.PasteMsg{Content: "sk-2"})
	_, listing = m.Update(press("enter"))
	answer("tiny")
	for range 5 {
		answer("")
	}
	if m.providerForm != nil {
		t.Fatalf("named: not saved: %q", m.providerForm.err)
	}
	runBatch(listing) // the list it no longer waits for
	if info := rt.Agent().Provider().Info(); info.Provider != "named" || info.ID != "tiny" || m.picker != nil {
		t.Errorf("a named model: %s/%s, picker %v", info.Provider, info.ID, m.picker != nil)
	}
	st, _ = settings.Load(home)
	if mo := st.Providers["named"].Models; len(mo) != 1 || mo[0].ContextWindow != 0 || mo[0].Reasoning {
		t.Errorf("named, all defaults: %+v", mo)
	}

	// Edit: "Change its models" starts at the model, prefilled; empty options keep each model's.
	submit(m, "/providers") // add, my-proxy, named
	m.Update(press("down"))
	m.Update(press("enter"))
	m.Update(press("down"))
	_, listing = m.Update(press("enter")) // Change its models
	for _, msg := range runBatch(listing) {
		m.Update(msg)
	}
	if f := m.providerForm; f == nil || f.step != stepModel || f.input.Value() != "big, tiny" {
		t.Fatalf("change models: %+v", f)
	}
	answer("tiny")
	for range 5 {
		answer("")
	}
	st, _ = settings.Load(home)
	if mo := st.Providers["my-proxy"].Models; len(mo) != 1 || mo[0].ID != "tiny" || mo[0].ContextWindow != 32000 || !mo[0].Reasoning {
		t.Errorf("after the edit: %+v", mo)
	}
	if m.picker != nil {
		m.Update(press("esc"))
	}

	// A local server: no key by default; an empty model means every model, asked at each start.
	submit(m, "/providers")
	m.Update(press("enter"))
	answer("local-one")
	answer(srv.URL)
	_, listing = m.Update(press("n"))
	for _, msg := range runBatch(listing) {
		m.Update(msg)
	}
	answer("")
	if m.providerForm != nil {
		t.Fatalf("local-one: %q", m.providerForm.err)
	}
	st, _ = settings.Load(home)
	if p := st.Providers["local-one"]; !p.Keyless || len(p.Models) != 0 {
		t.Errorf("local-one: %+v", p)
	}
	if m.picker != nil {
		m.Update(press("esc"))
	}

	// A server that lists nothing: an empty model is refused, a typed one taken.
	submit(m, "/providers")
	m.Update(press("enter"))
	answer("far-away")
	answer("http://127.0.0.1:1/v1")
	m.Update(press("y"))
	m.Update(tea.PasteMsg{Content: "sk-x"})
	_, listing = m.Update(press("enter"))
	for _, msg := range runBatch(listing) {
		m.Update(msg)
	}
	if !strings.Contains(plain(m.View().Content), "The server did not list its models") {
		t.Errorf("no list:\n%s", plain(m.View().Content))
	}
	answer("")
	if !strings.Contains(m.providerForm.err, "type a model ID") {
		t.Errorf("an empty model without a list: %q", m.providerForm.err)
	}
	answer("model-a, model-b")
	for range 5 {
		answer("")
	}
	st, _ = settings.Load(home)
	if p := st.Providers["far-away"]; len(p.Models) != 2 || p.Models[1].ID != "model-b" {
		t.Errorf("far-away: %+v", p)
	}
	if m.picker != nil {
		m.Update(press("esc"))
	}

	// Remove: the provider in use is refused; another goes, with confirmation.
	submit(m, "/providers") // add, far-away, local-one, my-proxy, named (in use)
	for range 4 {
		m.Update(press("down"))
	}
	m.Update(press("enter"))
	m.Update(press("down"))
	m.Update(press("down"))
	m.Update(press("enter")) // Remove
	if m.confirm == nil {
		t.Fatal("remove did not ask")
	}
	m.Update(press("y"))
	if !strings.Contains(transcript(m), "named is in use") {
		t.Error("removing the provider in use was not refused")
	}
	submit(m, "/providers")
	m.Update(press("down")) // far-away
	m.Update(press("enter"))
	m.Update(press("down"))
	m.Update(press("down"))
	m.Update(press("enter"))
	m.Update(press("y"))
	st, _ = settings.Load(home)
	if _, ok := st.Providers["far-away"]; ok {
		t.Error("far-away was not removed")
	}
	if !strings.Contains(transcript(m), "Removed provider far-away.") {
		t.Error("no confirmation of the removal")
	}

	// esc anywhere in the form saves nothing.
	submit(m, "/providers")
	m.Update(press("enter"))
	answer("never")
	m.Update(press("esc"))
	st, _ = settings.Load(home)
	if _, ok := st.Providers["never"]; ok || m.providerForm != nil || m.status != "provider not saved" {
		t.Errorf("esc: %q", m.status)
	}
}

func TestParseTokensAndYesNo(t *testing.T) {
	for in, want := range map[string]int{"32000": 32000, "32,000": 32000, "32k": 32000, "32K": 32000, "1M": 1_000_000, "1.5m": 1_500_000, "128_000": 128000} {
		if got, err := parseTokens(in); err != nil || got != want {
			t.Errorf("parseTokens(%q) = %d, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "lots", "-5", "0", "100", "1e12"} {
		if _, err := parseTokens(bad); err == nil {
			t.Errorf("parseTokens(%q) accepted", bad)
		}
	}
	for in, want := range map[string]bool{"y": true, "Yes": true, "n": false, "NO": false} {
		if got, err := parseYesNo(in); err != nil || got != want {
			t.Errorf("parseYesNo(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := parseYesNo("maybe"); err == nil {
		t.Error("maybe accepted")
	}
}

func TestSplitIDsAndLocalURL(t *testing.T) {
	if got := splitIDs("a, b,c  a\nd"); strings.Join(got, "|") != "a|b|c|d" {
		t.Errorf("splitIDs: %q", got)
	}
	for u, want := range map[string]bool{"http://localhost:1234/v1": true, "http://127.0.0.1:8000": true, "https://api.example.com/v1": false, "::": false} {
		if isLocalURL(u) != want {
			t.Errorf("isLocalURL(%q) = %v", u, !want)
		}
	}
}

// transcript is the whole transcript as plain text, whatever covers the screen.
func transcript(m *tuiModel) string { return plain(strings.Join(m.transcriptLines(120), "\n")) }
