package mcp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TangerineGlacier/larp/core/contract"
)

// maxOutputBytes bounds the model-facing text of one result, as in pi (Codex's limit): longer
// text keeps its start and end with the middle cut out.
const maxOutputBytes = 20 * 1024

// resultDetails is a result's structured data.
type resultDetails struct {
	Server string `json:"server"`
	Tool   string `json:"tool"`
}

// convert turns a server's result into the model's content: text and images, the rest
// described in words (pi's mapping, without saving binary data to files). Results the server
// marks as errors are error results.
func convert(server, tool string, r *sdk.CallToolResult) contract.ToolResult {
	var blocks contract.Blocks
	for _, c := range r.Content {
		blocks = append(blocks, block(c)...)
	}
	if len(r.Content) == 0 && r.StructuredContent != nil {
		if data, err := json.Marshal(r.StructuredContent); err == nil {
			blocks = append(blocks, &contract.TextBlock{Text: string(data)})
		}
	}
	if r.IsError && blocks.Text() == "" {
		blocks = append(blocks, &contract.TextBlock{Text: fmt.Sprintf("MCP tool %s/%s returned an error", server, tool)})
	}
	details, _ := json.Marshal(resultDetails{Server: server, Tool: tool})
	return contract.ToolResult{Content: limit(blocks), Details: details, IsError: r.IsError}
}

func block(c sdk.Content) contract.Blocks {
	text := func(s string) contract.Blocks { return contract.Blocks{&contract.TextBlock{Text: s}} }
	image := func(mime string, data []byte) contract.Blocks {
		return contract.Blocks{&contract.ImageBlock{MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)}}
	}
	switch c := c.(type) {
	case *sdk.TextContent:
		return text(c.Text)
	case *sdk.ImageContent:
		return image(c.MIMEType, c.Data)
	case *sdk.AudioContent:
		return text(fmt.Sprintf("[Audio (%s, %s) not shown]", c.MIMEType, formatSize(int64(len(c.Data)))))
	case *sdk.ResourceLink:
		var about []string
		if c.MIMEType != "" {
			about = append(about, c.MIMEType)
		}
		if c.Size != nil {
			about = append(about, formatSize(*c.Size))
		}
		title := c.Title
		if title == "" {
			title = c.Name
		}
		s := fmt.Sprintf("[Resource %s %q", c.URI, title)
		if len(about) > 0 {
			s += " (" + strings.Join(about, ", ") + ")"
		}
		if c.Description != "" {
			s += ": " + c.Description
		}
		return text(s + "]")
	case *sdk.EmbeddedResource:
		res := c.Resource
		if res == nil {
			return nil
		}
		switch {
		case res.Blob == nil:
			return text(res.Text)
		case strings.HasPrefix(res.MIMEType, "image/"):
			return image(res.MIMEType, res.Blob)
		case isTextType(res.MIMEType) && utf8.Valid(res.Blob):
			return text(string(res.Blob))
		}
		mime := res.MIMEType
		if mime == "" {
			mime = "unknown type"
		}
		return text(fmt.Sprintf("[Binary resource %s (%s, %s) not shown]", res.URI, mime, formatSize(int64(len(res.Blob)))))
	}
	return nil
}

// isTextType reports whether blobs of this media type are shown as text.
func isTextType(mime string) bool {
	t, _, _ := strings.Cut(mime, ";")
	t = strings.ToLower(strings.TrimSpace(t))
	return strings.HasPrefix(t, "text/") || t == "application/json" || strings.HasSuffix(t, "+json") || strings.HasSuffix(t, "+xml")
}

// formatSize is pi's: bytes, then KB and MB with one decimal.
func formatSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%dB", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1fKB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
}

// limit keeps the text within maxOutputBytes: when all text blocks together are longer, they
// become one text block in Codex's truncation format, followed by the images.
func limit(blocks contract.Blocks) contract.Blocks {
	var texts []string
	var images contract.Blocks
	for _, b := range blocks {
		switch b := b.(type) {
		case *contract.TextBlock:
			texts = append(texts, b.Text)
		case *contract.ImageBlock:
			images = append(images, b)
		}
	}
	all := strings.Join(texts, "\n")
	if len(all) <= maxOutputBytes {
		return blocks
	}
	isBoundary := func(i int) bool { return i >= len(all) || utf8.RuneStart(all[i]) }
	headEnd := maxOutputBytes / 2
	for headEnd > 0 && !isBoundary(headEnd) {
		headEnd--
	}
	tailStart := len(all) - (maxOutputBytes - maxOutputBytes/2)
	for tailStart < len(all) && !isBoundary(tailStart) {
		tailStart++
	}
	lines := strings.Count(all, "\n") + 1
	if strings.HasSuffix(all, "\n") {
		lines--
	}
	text := fmt.Sprintf("Warning: truncated output (original token count: %d)\nTotal output lines: %d\n\n%s…%d chars truncated…%s",
		(len(all)+3)/4, lines, all[:headEnd], utf8.RuneCountInString(all[headEnd:tailStart]), all[tailStart:])
	return append(contract.Blocks{&contract.TextBlock{Text: text}}, images...)
}
