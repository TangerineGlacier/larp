package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"github.com/TangerineGlacier/larp/core/contract"
)

// maxImageBytes caps an attached image: the providers refuse larger ones (Anthropic's limit is 5 MB).
const maxImageBytes = 5 << 20

// attachment is an image waiting in the editor to be sent with the next message.
type attachment struct {
	mime string
	data []byte
	name string // the file it came from, or "" for the clipboard
}

func (a attachment) block() *contract.ImageBlock {
	return &contract.ImageBlock{MimeType: a.mime, Data: base64.StdEncoding.EncodeToString(a.data)}
}

// imagePastedMsg carries the result of reading an image from the clipboard.
type imagePastedMsg struct {
	att *attachment // nil when the clipboard holds no image
	err error
}

// errNoClipboardImage means the clipboard holds no image (or this system cannot read one).
var errNoClipboardImage = errors.New("no image on the clipboard")

// imageMIMEs are the image types the providers accept.
var imageMIMEs = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// newAttachment checks data as an image and wraps it.
func newAttachment(data []byte, name string) (*attachment, error) {
	if len(data) == 0 {
		return nil, errNoClipboardImage
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("image is %s, over the %s limit", humanBytes(len(data)), humanBytes(maxImageBytes))
	}
	mime := http.DetectContentType(data)
	if !imageMIMEs[mime] {
		return nil, fmt.Errorf("not a PNG, JPEG, GIF or WebP image (%s)", mime)
	}
	return &attachment{mime: mime, data: data, name: name}, nil
}

// readClipboardImage returns a command that reads an image from the system clipboard: ctrl+v, or
// cmd+v on a Mac when the clipboard holds an image and no text. With orText, a clipboard without
// an image pastes its text instead, as ctrl+v did before it took images.
func readClipboardImage(orText bool) tea.Cmd {
	return func() tea.Msg {
		data, err := clipboardImage()
		if errors.Is(err, errNoClipboardImage) && orText {
			if text, terr := clipboard.ReadAll(); terr == nil && strings.TrimSpace(text) != "" {
				return tea.PasteMsg{Content: text}
			}
		}
		if err != nil {
			return imagePastedMsg{err: err}
		}
		att, err := newAttachment(data, "")
		return imagePastedMsg{att: att, err: err}
	}
}

// clipboardImage reads the clipboard's image as PNG (or whatever the system hands over).
func clipboardImage() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		// AppleScript writes the clipboard's PNG data to a file; it fails when there is none.
		f, err := os.CreateTemp("", "larp-paste-*.png")
		if err != nil {
			return nil, err
		}
		path := f.Name()
		_ = f.Close()
		defer os.Remove(path)
		script := []string{
			`set f to open for access (POSIX file "` + path + `") with write permission`,
			`try`,
			`write (the clipboard as «class PNGf») to f`,
			`on error`,
			`close access f`,
			`error "no image"`,
			`end try`,
			`close access f`,
		}
		var args []string
		for _, l := range script {
			args = append(args, "-e", l)
		}
		if err := exec.CommandContext(ctx, "osascript", args...).Run(); err != nil {
			return nil, errNoClipboardImage
		}
		return os.ReadFile(path)
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; $i = [Windows.Forms.Clipboard]::GetImage(); ` +
			`if ($i -eq $null) { exit 1 }; $m = New-Object IO.MemoryStream; ` +
			`$i.Save($m, [Drawing.Imaging.ImageFormat]::Png); [Console]::OpenStandardOutput().Write($m.ToArray(), 0, $m.Length)`
		return runClipboard(ctx, "powershell", "-NoProfile", "-STA", "-Command", ps)
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if out, err := runClipboard(ctx, "wl-paste", "--no-newline", "--type", "image/png"); err == nil {
			return out, nil
		}
	}
	return runClipboard(ctx, "xclip", "-selection", "clipboard", "-target", "image/png", "-out")
}

func runClipboard(ctx context.Context, name string, args ...string) ([]byte, error) {
	var out bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	c.Stdout = &out
	if err := c.Run(); err != nil || out.Len() == 0 {
		return nil, errNoClipboardImage
	}
	return out.Bytes(), nil
}

// imagePaths returns the image files a paste names, or nil when it is not only image paths. A file
// dragged into a terminal arrives as its path, quoted or with its spaces escaped, or as a file URL.
func imagePaths(paste, cwd string) []string {
	fields := splitShellWords(strings.TrimSpace(paste))
	if len(fields) == 0 {
		return nil
	}
	var out []string
	for _, f := range fields {
		if u, err := url.Parse(f); err == nil && u.Scheme == "file" {
			f = fileURLPath(u.Path)
		}
		if strings.HasPrefix(f, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				f = filepath.Join(home, f[2:])
			}
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(cwd, f)
		}
		switch strings.ToLower(filepath.Ext(f)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		default:
			return nil
		}
		if st, err := os.Stat(f); err != nil || st.IsDir() {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// fileURLPath is the file path a file URL's path names. On Windows that path is "/C:/dir/x.png".
func fileURLPath(p string) string {
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

// splitShellWords splits s on unquoted, unescaped whitespace, removing the quotes and escapes. On
// Windows a backslash is a path separator, so it escapes only a space (a dragged file's "my\ shot.png").
func splitShellWords(s string) []string {
	var (
		out   []string
		cur   strings.Builder
		quote rune
		esc   bool
		any   bool
	)
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'' && (runtime.GOOS != "windows" || i+1 < len(runes) && runes[i+1] == ' '):
			esc, any = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, any = r, true
		case quote == 0 && (r == ' ' || r == '\t' || r == '\n'):
			if any {
				out = append(out, cur.String())
				cur.Reset()
				any = false
			}
		default:
			cur.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, cur.String())
	}
	return out
}

// attachFiles reads image files into the editor's attachments.
func (m *tuiModel) attachFiles(paths []string) {
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			m.status = "image: " + err.Error()
			continue
		}
		att, err := newAttachment(data, filepath.Base(p))
		if err != nil {
			m.status = filepath.Base(p) + ": " + err.Error()
			continue
		}
		m.addAttachment(att)
	}
}

func (m *tuiModel) addAttachment(a *attachment) {
	m.editor.images = append(m.editor.images, a)
	m.status = fmt.Sprintf("attached image #%d (%s) · backspace in an empty editor removes it", len(m.editor.images), describeAttachment(a))
	if p := m.agent.Provider(); p != nil && !p.Info().SupportsImages {
		m.status = fmt.Sprintf("attached image #%d, but %s cannot see images: /model to switch", len(m.editor.images), p.Info().ID)
	}
}

func describeAttachment(a *attachment) string {
	kind := strings.TrimPrefix(a.mime, "image/")
	if a.name != "" {
		return a.name + ", " + humanBytes(len(a.data))
	}
	return kind + ", " + humanBytes(len(a.data))
}

// imagesLine renders the attachments waiting in the editor, or "" when there are none.
func (m *tuiModel) imagesLine() string {
	if len(m.editor.images) == 0 {
		return ""
	}
	var chips []string
	for i, a := range m.editor.images {
		chips = append(chips, tuiToolStyle.Render("▣")+" "+tuiStatusStyle.Render(fmt.Sprintf("image #%d", i+1))+" "+tuiFaintStyle.Render(describeAttachment(a)))
	}
	return lipgloss.NewStyle().MaxWidth(max(m.width, 1)).Render(" " + strings.Join(chips, "   "))
}

// imageCount counts the images in a message's content.
func imageCount(c contract.Blocks) int {
	n := 0
	for _, b := range c {
		if _, ok := b.(*contract.ImageBlock); ok {
			n++
		}
	}
	return n
}

func humanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
