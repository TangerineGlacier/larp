package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSplitShellWords(t *testing.T) {
	for in, want := range map[string][]string{
		`/a/b.png`:                 {"/a/b.png"},
		`/a/my\ shot.png /c.png`:   {"/a/my shot.png", "/c.png"},
		`'/a/my shot.png'`:         {"/a/my shot.png"},
		`"/a/x y.png"  '/b z.png'`: {"/a/x y.png", "/b z.png"},
		"  \n":                     nil,
	} {
		got := splitShellWords(in)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("splitShellWords(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImagePaths(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "Screen Shot.png")
	if err := os.WriteFile(shot, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	escaped := strings.ReplaceAll(shot, " ", `\ `)
	slashed := filepath.ToSlash(shot)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // file:///C:/dir/x.png
	}
	for _, in := range []string{escaped, "'" + shot + "'", "file://" + strings.ReplaceAll(slashed, " ", "%20"), "Screen\\ Shot.png"} {
		if got := imagePaths(in, dir); len(got) != 1 || got[0] != shot {
			t.Errorf("imagePaths(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"look at this", filepath.Join(dir, "notes.txt"), filepath.Join(dir, "gone.png"), escaped + " and more"} {
		if got := imagePaths(in, dir); got != nil {
			t.Errorf("imagePaths(%q) = %q, want nil", in, got)
		}
	}
}

func TestNewAttachment(t *testing.T) {
	if a, err := newAttachment(pngBytes(t), "x.png"); err != nil || a.mime != "image/png" {
		t.Errorf("png: %+v %v", a, err)
	}
	if _, err := newAttachment([]byte("plain text, not an image"), ""); err == nil {
		t.Error("text accepted as an image")
	}
	if _, err := newAttachment(make([]byte, maxImageBytes+1), ""); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("oversize: %v", err)
	}
	if _, err := newAttachment(nil, ""); !errors.Is(err, errNoClipboardImage) {
		t.Errorf("empty: %v", err)
	}
}

func TestPasteImageAndSend(t *testing.T) {
	defer verifyNoLeaks(t)
	p := larptest.NewMockProvider(larptest.Turn().Text("a tiny square").Build())
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	shot := filepath.Join(rt.Env().CWD(), "shot.png")
	if err := os.WriteFile(shot, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	// Dragging the file in pastes its path: it becomes an attachment, not text.
	m.Update(tea.PasteMsg{Content: shot})
	if len(m.editor.images) != 1 || m.editor.value() != "" {
		t.Fatalf("after pasting a path: %d images, editor %q", len(m.editor.images), m.editor.value())
	}
	if !strings.Contains(plain(m.View().Content), "image #1") {
		t.Error("no attachment chip")
	}
	// backspace in the empty editor drops it; paste it again.
	m.Update(press("backspace"))
	if len(m.editor.images) != 0 {
		t.Fatal("backspace kept the image")
	}
	m.Update(tea.PasteMsg{Content: shot})

	// An empty paste (cmd+v with only an image on the clipboard) reads the clipboard.
	if _, cmd := m.Update(tea.PasteMsg{Content: ""}); cmd == nil {
		t.Error("empty paste did not read the clipboard")
	}
	// The clipboard's answer lands as a second attachment.
	att, _ := newAttachment(pngBytes(t), "")
	m.Update(imagePastedMsg{att: att})
	m.Update(imagePastedMsg{err: errNoClipboardImage})
	if len(m.editor.images) != 2 || !strings.Contains(m.status, "no image") {
		t.Fatalf("clipboard: %d images, status %q", len(m.editor.images), m.status)
	}

	// Ordinary text still pastes as text.
	m.Update(tea.PasteMsg{Content: "what is this?"})
	if m.editor.value() != "what is this?" {
		t.Fatalf("text paste: %q", m.editor.value())
	}
	m.Update(press("enter"))
	drainRun(t, m)
	reqs := p.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	var user *contract.UserMessage
	for _, msg := range reqs[0].Messages {
		if u, ok := msg.(*contract.UserMessage); ok {
			user = u
		}
	}
	if user == nil || user.Content.Text() != "what is this?" || imageCount(user.Content) != 2 {
		t.Fatalf("sent %+v", user)
	}
	img := user.Content[1].(*contract.ImageBlock)
	if raw, err := base64.StdEncoding.DecodeString(img.Data); err != nil || img.MimeType != "image/png" || !bytes.Equal(raw, pngBytes(t)) {
		t.Errorf("image block %s, %v", img.MimeType, err)
	}
	if len(m.editor.images) != 0 {
		t.Error("attachments kept after sending")
	}
	if view := plain(m.View().Content); !strings.Contains(view, "2 images") {
		t.Errorf("transcript does not show the images:\n%s", view)
	}
}

func TestImagesRefusedForTextOnlyModel(t *testing.T) {
	info := larptest.DefaultModel
	info.SupportsImages = false
	p := larptest.NewMockProvider(larptest.Turn().Text("ok").Build()).WithInfo(info)
	rt := newRuntime(t, p, "")
	m := newTUIModel(context.Background(), rt, nil)
	defer m.close()
	att, _ := newAttachment(pngBytes(t), "")
	m.Update(imagePastedMsg{att: att})
	if !strings.Contains(m.status, "cannot see images") {
		t.Errorf("attach status %q", m.status)
	}
	submit(m, "describe it")
	if m.running || p.Calls() != 0 || len(m.editor.images) != 1 || m.editor.value() != "describe it" {
		t.Errorf("sent to a text-only model: running %v, calls %d, images %d, editor %q", m.running, p.Calls(), len(m.editor.images), m.editor.value())
	}
}
