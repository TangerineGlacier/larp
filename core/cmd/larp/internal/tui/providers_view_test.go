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

// pressCmd presses key and runs the command it returns, delivering its message (the model list).
func pressCmd(m *tuiModel, key string) {
	_, cmd := m.Update(press(key))
	for _, msg := range runBatch(cmd) {
		if _, ok := msg.(providerModelsMsg); ok {
			m.Update(msg)
		}
	}
}

// TestProvidersView (TUI-033): a provider is added, edited and removed from /providers, without
// editing settings.json, and its models are usable at once.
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

	// The list: "add a provider" first.
	submit(m, "/providers")
	if m.picker == nil || m.picker.kind != pickProviders || m.picker.all[0].value != "+add" {
		t.Fatalf("/providers: %+v", m.picker)
	}
	m.Update(press("enter"))
	if m.providerForm == nil || m.providerForm.step != stepName {
		t.Fatal("add did not open the form")
	}

	// Name: checked as it is entered.
	typeInto(m, "openai")
	m.Update(press("enter"))
	if !strings.Contains(m.providerForm.err, "built in") {
		t.Errorf("a built-in name: %q", m.providerForm.err)
	}
	m.providerForm.input.SetValue("")
	typeInto(m, "my-proxy")
	m.Update(press("enter"))
	if m.providerForm.step != stepURL || m.providerForm.name != "my-proxy" {
		t.Fatalf("after the name: step %d, err %q", m.providerForm.step, m.providerForm.err)
	}

	// URL without a scheme; a local one defaults to no key, but this one needs a key.
	typeInto(m, strings.TrimPrefix(srv.URL, "http://")+"/v1")
	m.Update(press("enter"))
	if f := m.providerForm; f.step != stepNeedsKey || f.baseURL != srv.URL+"/v1" || !f.keyless {
		t.Fatalf("after the URL: %+v", f)
	}
	if view := plain(m.View().Content); !strings.Contains(view, "Does it need an API key? [y/N]") {
		t.Errorf("the key question:\n%s", view)
	}
	m.Update(press("y"))
	if m.providerForm.step != stepKey {
		t.Fatal("y did not ask for the key")
	}
	m.Update(press("enter"))
	if !strings.Contains(m.providerForm.err, "paste the key") {
		t.Errorf("an empty key: %q", m.providerForm.err)
	}
	m.Update(tea.PasteMsg{Content: "sk-test-key"})
	if strings.Contains(plain(m.View().Content), "sk-test-key") {
		t.Error("the key is shown in clear")
	}
	pressCmd(m, "enter") // lists the models
	f := m.providerForm
	if f.step != stepModels || len(f.found) != 2 || !f.selected["tiny"] || !f.selected["big"] {
		t.Fatalf("models step: %+v", f)
	}
	if reqs := srv.requests(); len(reqs) != 1 || reqs[0] != "/v1/models Bearer sk-test-key" {
		t.Errorf("listing sent %q", reqs)
	}
	view := plain(m.View().Content)
	if !strings.Contains(view, "[x] big") || !strings.Contains(view, "[x] tiny") || strings.Contains(view, "embedding") {
		t.Errorf("model list:\n%s", view)
	}
	m.Update(press("space")) // untick big (the first row)
	m.Update(press("enter"))
	if m.providerForm != nil {
		t.Fatalf("not saved: %q", m.providerForm.err)
	}
	st, _ := settings.Load(home)
	if p := st.Providers["my-proxy"]; p.BaseURL != srv.URL+"/v1" || p.Keyless || len(p.Models) != 1 || p.Models[0].ID != "tiny" {
		t.Errorf("settings.json: %+v", p)
	}
	if !strings.Contains(transcript(m), "Added provider my-proxy") {
		t.Error("no confirmation")
	}

	// Its models are offered at once; choosing one and asking works, with the stored key.
	if m.picker == nil || m.picker.kind != pickModel || !strings.Contains(plain(m.picker.view()), "my-proxy") {
		t.Fatal("the new provider's models were not offered")
	}
	m.Update(press("enter"))
	if info := rt.Agent().Provider().Info(); info.Provider != "my-proxy" || info.ID != "tiny" {
		t.Fatalf("switched to %s/%s", info.Provider, info.ID)
	}
	submit(m, "hi")
	drainRun(t, m)
	if !strings.Contains(plain(m.View().Content), "hello from my proxy") {
		t.Errorf("no reply:\n%s", plain(m.View().Content))
	}
	if reqs := srv.requests(); reqs[len(reqs)-1] != "/v1/chat/completions Bearer sk-test-key" {
		t.Errorf("chat sent %q", reqs[len(reqs)-1])
	}

	// Edit: enter keeps the stored key; both models are ticked now.
	submit(m, "/providers")
	if view := plain(m.picker.view()); !strings.Contains(view, "my-proxy") || !strings.Contains(view, "1 model · key stored · in use") {
		t.Errorf("the list:\n%s", view)
	}
	m.Update(press("down"))
	m.Update(press("enter")) // its actions
	if m.picker == nil || m.picker.kind != pickProviderAction {
		t.Fatal("no actions")
	}
	m.Update(press("enter")) // Edit
	if f := m.providerForm; f == nil || f.step != stepURL || !f.editing || !f.hasKey {
		t.Fatalf("edit: %+v", f)
	}
	m.Update(press("enter")) // the URL as it is
	m.Update(press("enter")) // it needs a key (as before)
	pressCmd(m, "enter")     // the key as it is
	if f := m.providerForm; f.step != stepModels || !f.selected["tiny"] || f.selected["big"] {
		t.Fatalf("edit, models: %+v", f)
	}
	if reqs := srv.requests(); !strings.HasSuffix(reqs[len(reqs)-1], "Bearer sk-test-key") {
		t.Errorf("listing while editing sent %q", reqs[len(reqs)-1])
	}
	m.Update(press("a"))
	m.Update(press("enter"))
	st, _ = settings.Load(home)
	if p := st.Providers["my-proxy"]; len(p.Models) != 2 {
		t.Errorf("after the edit: %+v", p)
	}
	m.Update(press("esc")) // the model picker it offers

	// A local server: no key by default, and every model, asked at each start.
	submit(m, "/providers")
	m.Update(press("enter"))
	typeInto(m, "local-one")
	m.Update(press("enter"))
	typeInto(m, srv.URL)
	m.Update(press("enter"))
	pressCmd(m, "n")
	if f := m.providerForm; f.step != stepModels || !f.askEach {
		t.Fatalf("keyless models step: %+v", f)
	}
	if view := plain(m.View().Content); !strings.Contains(view, "[x] Every model it serves, asked at each start") {
		t.Errorf("keyless list:\n%s", view)
	}
	m.Update(press("enter"))
	st, _ = settings.Load(home)
	if p := st.Providers["local-one"]; !p.Keyless || len(p.Models) != 0 {
		t.Errorf("local-one: %+v", p)
	}
	m.Update(press("esc"))

	// A server that lists nothing: the IDs are typed.
	submit(m, "/providers")
	m.Update(press("enter"))
	typeInto(m, "far-away")
	m.Update(press("enter"))
	typeInto(m, "http://127.0.0.1:1/v1")
	m.Update(press("enter"))
	m.Update(press("y"))
	m.Update(tea.PasteMsg{Content: "sk-x"})
	pressCmd(m, "enter")
	if f := m.providerForm; f.step != stepManual || !strings.Contains(f.listErr, "could not list the models") {
		t.Fatalf("unreachable server: %+v", f)
	}
	typeInto(m, "model-a, model-b")
	m.Update(press("enter"))
	st, _ = settings.Load(home)
	if p := st.Providers["far-away"]; len(p.Models) != 2 || p.Models[1].ID != "model-b" {
		t.Errorf("far-away: %+v", p)
	}
	m.Update(press("esc"))

	// Remove: the provider in use is refused; another goes, with confirmation.
	submit(m, "/providers") // add, far-away, local-one, my-proxy
	for range 3 {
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
	if !strings.Contains(transcript(m), "my-proxy is in use") {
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
	typeInto(m, "never")
	m.Update(press("enter"))
	m.Update(press("esc"))
	st, _ = settings.Load(home)
	if _, ok := st.Providers["never"]; ok || m.providerForm != nil || m.status != "provider not saved" {
		t.Errorf("esc: %q", m.status)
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
