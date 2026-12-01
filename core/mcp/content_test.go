package mcp

import (
	"encoding/base64"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TangerineGlacier/larp/core/contract"
)

func blocksText(r contract.ToolResult) string { return r.Content.Text() }

func TestConvertContentBlocks(t *testing.T) {
	size := int64(2048)
	png := []byte{0x89, 'P', 'N', 'G'}
	r := convert("gh", "t", &sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: "hello"},
		&sdk.ImageContent{Data: png, MIMEType: "image/png"},
		&sdk.AudioContent{Data: []byte("abc"), MIMEType: "audio/wav"},
		&sdk.ResourceLink{URI: "file:///a.txt", Name: "a", Title: "A file", MIMEType: "text/plain", Size: &size, Description: "notes"},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///b.md", Text: "embedded text"}},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///c.json", MIMEType: "application/json", Blob: []byte(`{"k":1}`)}},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///d.png", MIMEType: "image/png", Blob: png}},
		&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: "file:///e.bin", MIMEType: "application/zip", Blob: []byte("zip")}},
	}})
	if r.IsError {
		t.Error("not an error")
	}
	var texts []string
	var images []*contract.ImageBlock
	for _, b := range r.Content {
		switch b := b.(type) {
		case *contract.TextBlock:
			texts = append(texts, b.Text)
		case *contract.ImageBlock:
			images = append(images, b)
		}
	}
	want := []string{
		"hello",
		"[Audio (audio/wav, 3B) not shown]",
		`[Resource file:///a.txt "A file" (text/plain, 2.0KB): notes]`,
		"embedded text",
		`{"k":1}`,
		"[Binary resource file:///e.bin (application/zip, 3B) not shown]",
	}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Errorf("texts\n got %q\nwant %q", texts, want)
	}
	if len(images) != 2 || images[0].MimeType != "image/png" || images[0].Data != base64.StdEncoding.EncodeToString(png) || images[1].Data != images[0].Data {
		t.Errorf("images %+v", images)
	}
	if string(r.Details) != `{"server":"gh","tool":"t"}` {
		t.Errorf("details %s", r.Details)
	}
}

func TestConvertStructuredAndErrors(t *testing.T) {
	r := convert("gh", "t", &sdk.CallToolResult{Content: []sdk.Content{}, StructuredContent: map[string]any{"n": 2}})
	if blocksText(r) != `{"n":2}` {
		t.Errorf("structured %q", blocksText(r))
	}
	r = convert("gh", "t", &sdk.CallToolResult{IsError: true})
	if !r.IsError || blocksText(r) != "MCP tool gh/t returned an error" {
		t.Errorf("error %+v %q", r.IsError, blocksText(r))
	}
	r = convert("gh", "t", &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "no such repo"}}})
	if !r.IsError || blocksText(r) != "no such repo" {
		t.Errorf("error text %q", blocksText(r))
	}
	r = convert("gh", "t", &sdk.CallToolResult{})
	if blocksText(r) != "" || r.IsError || len(r.Content) != 0 {
		t.Errorf("empty %+v", r)
	}
}

func TestLongOutputIsCutInTheMiddle(t *testing.T) {
	short := strings.Repeat("a", maxOutputBytes)
	if got := blocksText(convert("s", "t", &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: short}}})); got != short {
		t.Error("text within the limit was changed")
	}
	// 30 KB in three lines, with a multi-byte character where the cut falls.
	long := strings.Repeat("h", 10*1024-1) + "é" + "\n" + strings.Repeat("m", 10*1024) + "\n" + strings.Repeat("t", 10*1024)
	r := convert("s", "t", &sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: long},
		&sdk.ImageContent{Data: []byte("img"), MIMEType: "image/png"},
	}})
	if len(r.Content) != 2 {
		t.Fatalf("%d blocks", len(r.Content))
	}
	text := r.Content[0].(*contract.TextBlock).Text
	head := "Warning: truncated output (original token count: 7681)\nTotal output lines: 3\n\n"
	if !strings.HasPrefix(text, head) {
		t.Errorf("header %q", text[:min(len(text), 120)])
	}
	body := strings.TrimPrefix(text, head)
	if !strings.HasPrefix(body, strings.Repeat("h", 10*1024-1)+"…") || !strings.HasSuffix(body, strings.Repeat("t", 10*1024)) {
		t.Errorf("the start or the end is not kept")
	}
	if !strings.Contains(body, "…10243 chars truncated…") {
		t.Errorf("marker missing: %q", body[10*1024-5:10*1024+40])
	}
	if _, ok := r.Content[1].(*contract.ImageBlock); !ok {
		t.Error("the image is not kept after the text")
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0B", 1023: "1023B", 1024: "1.0KB", 1536: "1.5KB", 5 << 20: "5.0MB"} {
		if got := formatSize(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
