package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

var (
	codeHeaderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#7A7A7A"))
	codeGutterStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#5C6370"))
)

type codeBlock struct {
	lang string
	code string
}

// resolveLexer finds a Chroma lexer by explicit language name, filename match, or content analysis.
func resolveLexer(hint, code string) (chroma.Lexer, string) {
	hint = strings.TrimSpace(hint)
	if hint != "" {
		if l := lexers.Get(hint); l != nil {
			return chroma.Coalesce(l), strings.ToLower(l.Config().Name)
		}
		if l := lexers.Match(hint); l != nil {
			return chroma.Coalesce(l), strings.ToLower(l.Config().Name)
		}
	}
	if strings.TrimSpace(code) != "" {
		if l := lexers.Analyse(code); l != nil {
			return chroma.Coalesce(l), strings.ToLower(l.Config().Name)
		}
	}
	return chroma.Coalesce(lexers.Fallback), "text"
}

// highlightCode syntax-highlights code using Chroma and optionally adds line numbers.
func highlightCode(code, hint string, lineNumbers bool) (rendered, lang string) {
	code = strings.TrimSuffix(code, "\n")
	lexer, lang := resolveLexer(hint, code)

	highlighted := code
	style := styles.Get("monokai")
	if style == nil {
		style = styles.Fallback
	}
	formatter := formatters.Get("terminal256")
	if formatter != nil {
		if it, err := lexer.Tokenise(nil, code); err == nil {
			var buf bytes.Buffer
			if err := formatter.Format(&buf, style, it); err == nil {
				highlighted = strings.TrimSuffix(buf.String(), "\n")
			}
		}
	}

	if !lineNumbers {
		return highlighted, lang
	}

	rawLines := strings.Split(highlighted, "\n")
	digits := max(len(strconv.Itoa(len(rawLines))), 2)
	var b strings.Builder
	b.Grow(len(highlighted) + len(rawLines)*(digits+8))
	for i, line := range rawLines {
		if i > 0 {
			b.WriteByte('\n')
		}
		gutter := codeGutterStyle.Render(fmt.Sprintf(" %*d │ ", digits, i+1))
		b.WriteString(gutter)
		b.WriteString(line)
	}
	return b.String(), lang
}

// formatCodeBlock renders a fenced code block with a language header and line numbers.
func formatCodeBlock(code, langHint string, index int) string {
	body, lang := highlightCode(code, langHint, true)
	label := lang
	if index > 0 {
		label = fmt.Sprintf("%s #%d", lang, index)
	}
	header := codeHeaderStyle.Render("  ── " + label + " ──")
	return header + "\n" + body
}

func codePlaceholder(i int) string {
	return fmt.Sprintf("LARPCODEBLOCK%dTOKEN", i)
}

// splitFencedCodeBlocks extracts CommonMark fenced code blocks (``` or ~~~), including
// unclosed trailing fences during streaming, replacing each with a plain alphanumeric token.
func splitFencedCodeBlocks(src string) (replaced string, blocks []codeBlock) {
	lines := strings.Split(src, "\n")
	var out []string
	inFence := false
	var fenceChar byte
	fenceLen := 0
	var fenceLang string
	var buf []string

	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if !inFence {
			if indent <= 3 {
				if ch, n, rest, ok := parseFenceLine(trimmed); ok {
					inFence = true
					fenceChar = ch
					fenceLen = n
					fenceLang = firstToken(rest)
					buf = buf[:0]
					continue
				}
			}
			out = append(out, line)
			continue
		}
		if indent <= 3 {
			if ch, n, rest, ok := parseFenceLine(trimmed); ok && ch == fenceChar && n >= fenceLen && strings.TrimSpace(rest) == "" {
				idx := len(blocks)
				blocks = append(blocks, codeBlock{lang: fenceLang, code: strings.Join(buf, "\n")})
				out = append(out, "", codePlaceholder(idx), "")
				inFence = false
				continue
			}
		}
		buf = append(buf, line)
	}

	if inFence {
		idx := len(blocks)
		blocks = append(blocks, codeBlock{lang: fenceLang, code: strings.Join(buf, "\n")})
		out = append(out, "", codePlaceholder(idx), "")
	}

	return strings.Join(out, "\n"), blocks
}

func parseFenceLine(s string) (ch byte, count int, rest string, ok bool) {
	if len(s) < 3 || (s[0] != '`' && s[0] != '~') {
		return 0, 0, "", false
	}
	ch = s[0]
	for count < len(s) && s[count] == ch {
		count++
	}
	if count < 3 {
		return 0, 0, "", false
	}
	rest = s[count:]
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, "", false
	}
	return ch, count, rest, true
}

func firstToken(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
