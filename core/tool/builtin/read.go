package builtin

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"image"
	_ "image/gif"  // register GIF for image.DecodeConfig
	_ "image/jpeg" // register JPEG
	_ "image/png"  // register PNG
	"io"
	"strings"
	"unicode/utf8"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/tool"
)

// Read limits.
const (
	readMaxLineRunes = 2000
	readMaxImage     = 5 << 20
	sniffBytes       = 8 << 10
)

const readDescription = `Read a file. Returns its lines numbered from 1, as "<line number><tab><content>".

- Reads at most 2000 lines or 50 KB per call. For longer files, the output ends with a note telling you the offset to continue from; use offset and limit to page through.
- Lines longer than 2000 characters are cut.
- Images (PNG, JPEG, GIF, WebP) are returned as images when the model supports them.
- Binary files are refused.
- Read a file before you edit or overwrite it: edits to files you have not read, or that changed since you read them, are refused.`

var readSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "File to read, absolute or relative to the working directory."},
    "offset": {"type": "integer", "minimum": 1, "description": "First line to show (1-based). Default 1."},
    "limit": {"type": "integer", "minimum": 1, "description": "Maximum number of lines to show. Default 2000."}
  },
  "required": ["path"],
  "additionalProperties": false
}`)

type readParams struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// ReadDetails is the read tool's Details payload.
type ReadDetails struct {
	Path       string `json:"path"`
	TotalLines int    `json:"totalLines"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	Truncated  bool   `json:"truncated"`
	Image      string `json:"image,omitempty"` // MIME type when the file is an image
}

// Read returns the read tool.
func Read() contract.Tool {
	spec := contract.ToolSpec{Name: "read", Description: readDescription, InputSchema: readSchema}
	return tool.New(spec, runRead).
		WithConcurrency(func(readParams, *contract.ToolContext) contract.Concurrency { return tool.Shared() })
}

func runRead(ctx context.Context, p readParams, tc *contract.ToolContext) (contract.ToolResult, error) {
	t, err := resolve(ctx, tc, p.Path)
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	st, err := tc.Env.Stat(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read %s: %v", t.show, err)), nil
	}
	switch {
	case st == nil:
		return tool.Fail(fmt.Sprintf("File not found: %s", t.show)), nil
	case st.Type == contract.TypeDir:
		return tool.Fail(fmt.Sprintf("%s is a directory. Use ls to list it.", t.show)), nil
	case st.Type != contract.TypeFile:
		return tool.Fail(fmt.Sprintf("%s is not a regular file.", t.show)), nil
	}

	f, err := tc.Env.OpenFile(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read %s: %v", t.show, err)), nil
	}
	defer f.Close()
	h := sha256.New()
	br := bufio.NewReaderSize(io.TeeReader(f, h), 64<<10)
	head, _ := br.Peek(sniffBytes) // a short peek just means a short file

	if mime := imageMIME(head); mime != "" {
		return readImage(tc, t, st, br, h, mime)
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return tool.Fail(fmt.Sprintf("%s appears to be a binary file (%d bytes); read cannot display it.", t.show, st.Size)), nil
	}

	offset, limit := max(p.Offset, 1), p.Limit
	if limit <= 0 {
		limit = tool.DefaultMaxLines
	}
	win, err := scanWindow(br, offset, limit)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read %s: %v", t.show, err)), nil
	}
	recordFile(tc, t, st, hex.EncodeToString(h.Sum(nil)))

	details := ReadDetails{Path: t.show, TotalLines: win.total, StartLine: offset}
	if win.total == 0 {
		details.StartLine = 0
		return tool.WithDetails(tool.Text(fmt.Sprintf("(%s is empty)", t.show)), details), nil
	}
	if offset > win.total {
		return tool.Fail(fmt.Sprintf("Offset %d is beyond end of file (%d lines total)", offset, win.total)), nil
	}
	end := offset + len(win.lines) - 1
	details.EndLine = end
	details.Truncated = end < win.total || win.cutLines > 0

	var sb strings.Builder
	for i, l := range win.lines {
		fmt.Fprintf(&sb, "%6d\t%s\n", offset+i, l)
	}
	// The notices are pi's: a limit the caller asked for says how much is left, a limit of the tool says where it stopped.
	switch {
	case end >= win.total:
	case p.Limit > 0 && len(win.lines) == p.Limit:
		fmt.Fprintf(&sb, "\n[%d more lines in file. Use offset=%d to continue.]", win.total-end, end+1)
	case len(win.lines) < tool.DefaultMaxLines && (p.Limit <= 0 || len(win.lines) < p.Limit):
		fmt.Fprintf(&sb, "\n[Showing lines %d-%d of %d (%s limit). Use offset=%d to continue.]", offset, end, win.total, formatSize(tool.DefaultMaxBytes), end+1)
	default:
		fmt.Fprintf(&sb, "\n[Showing lines %d-%d of %d. Use offset=%d to continue.]", offset, end, win.total, end+1)
	}
	return tool.WithDetails(tool.Text(strings.TrimSuffix(sb.String(), "\n")), details), nil
}

// window is the part of a file a read call shows.
type window struct {
	lines    []string // display lines (BOM and \r removed, long lines cut)
	total    int      // lines in the whole file
	cutLines int      // lines cut at readMaxLineRunes
}

// scanWindow reads every line of r (so the caller's hash covers the whole file), keeping
// lines offset..offset+limit-1 until the output byte budget is spent.
func scanWindow(r *bufio.Reader, offset, limit int) (window, error) {
	var w window
	budget := tool.DefaultMaxBytes
	keepBytes := readMaxLineRunes*utf8.UTFMax + 1
	full := false
	for {
		line, more, err := readLine(r, keepBytes)
		if err != nil {
			return w, err
		}
		if !more {
			return w, nil
		}
		w.total++
		if w.total == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if full || w.total < offset || len(w.lines) == limit {
			continue
		}
		line = strings.TrimSuffix(line, "\r")
		if !utf8.ValidString(line) {
			line = strings.ToValidUTF8(line, "\ufffd")
		}
		if cut, ok := tool.TruncateLine(line, readMaxLineRunes); ok {
			line = cut + "… [line truncated]"
			w.cutLines++
		}
		cost := len(line) + 8 // number column, tab, newline
		if budget-cost < 0 && len(w.lines) > 0 {
			full = true
			continue
		}
		budget -= cost
		w.lines = append(w.lines, line)
	}
}

// readLine returns the next line without its "\n", keeping at most keep bytes of it (the
// rest is read and discarded). more is false at end of input.
func readLine(r *bufio.Reader, keep int) (line string, more bool, err error) {
	var buf []byte
	read := false
	for {
		chunk, err := r.ReadSlice('\n')
		if len(chunk) > 0 {
			read = true
			if room := keep - len(buf); room > 0 {
				buf = append(buf, chunk[:min(room, len(chunk))]...)
			}
		}
		switch {
		case err == nil:
			return strings.TrimSuffix(string(buf), "\n"), true, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return string(buf), read, nil
		default:
			return "", false, err
		}
	}
}

// imageMIME recognizes images by their magic bytes.
func imageMIME(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return "image/gif"
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

func readImage(tc *contract.ToolContext, t target, st *contract.FileStat, r io.Reader, h hash.Hash, mime string) (contract.ToolResult, error) {
	if !tc.Model.SupportsImages {
		return tool.Fail(fmt.Sprintf("%s is an image (%s), but the current model cannot read images.", t.show, mime)), nil
	}
	if st.Size > readMaxImage {
		return tool.Fail(fmt.Sprintf("%s is an image of %d bytes; images over %d bytes are not sent to the model.", t.show, st.Size, readMaxImage)), nil
	}
	data, err := io.ReadAll(io.LimitReader(r, readMaxImage+1))
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read %s: %v", t.show, err)), nil
	}
	recordFile(tc, t, st, hex.EncodeToString(h.Sum(nil)))
	desc := fmt.Sprintf("Image %s (%s, %d bytes", t.show, mime, len(data))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		desc += fmt.Sprintf(", %dx%d", cfg.Width, cfg.Height)
	}
	desc += ")"
	res := contract.ToolResult{Content: contract.Blocks{
		&contract.TextBlock{Text: desc},
		&contract.ImageBlock{MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)},
	}}
	return tool.WithDetails(res, ReadDetails{Path: t.show, Image: mime}), nil
}
