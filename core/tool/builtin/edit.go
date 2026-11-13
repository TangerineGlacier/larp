package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/internal/textedit"
	"github.com/TangerineGlacier/larp/core/tool"
)

// editMaxBytes is the largest file the edit tool will load.
const editMaxBytes = 10 << 20

const editDescription = `Edit a file by text replacement.

- Each edit replaces oldText with newText. oldText should match the file exactly, including indentation and whitespace, and must be unique unless replaceAll is true.
- If oldText differs from the file only in trailing whitespace, curly quotes, Unicode dashes, special spaces or compatibility forms (such as fullwidth letters), it is matched anyway, and the lines it touches are rewritten with plain ASCII quotes, dashes and spaces. Other lines are left byte for byte.
- Several edits can be made to one file in a single call. Every edit is matched against the original file (not against earlier edits), edits must not overlap, and either all of them apply or none do.
- Line endings (LF or CRLF), a byte-order mark, and the trailing newline are preserved automatically; write oldText and newText with plain \n line endings.
- Keep oldText as short as possible while still unique. Merge nearby changes into one edit.
- Edits to files that changed on disk since you last read them are refused; read them again first. To create a new file, use write.`

var editSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "File to edit, absolute or relative to the working directory."},
    "edits": {
      "type": "array",
      "minItems": 1,
      "description": "Replacements, all matched against the original file.",
      "items": {
        "type": "object",
        "properties": {
          "oldText": {"type": "string", "minLength": 1, "description": "Exact text to replace."},
          "newText": {"type": "string", "description": "Replacement text."},
          "replaceAll": {"type": "boolean", "description": "Replace every occurrence instead of requiring a unique match."}
        },
        "required": ["oldText", "newText"],
        "additionalProperties": false
      }
    }
  },
  "required": ["path", "edits"],
  "additionalProperties": false
}`)

type editParams struct {
	Path  string `json:"path"`
	Edits []struct {
		OldText    string `json:"oldText"`
		NewText    string `json:"newText"`
		ReplaceAll bool   `json:"replaceAll"`
	} `json:"edits"`
}

// EditDetails is the edit tool's Details payload.
type EditDetails struct {
	Path             string `json:"path"`
	Diff             string `json:"diff"`
	DiffTruncated    bool   `json:"diffTruncated,omitempty"`
	FirstChangedLine int    `json:"firstChangedLine"`
	Replacements     int    `json:"replacements"`
	// FuzzyMatch is true when an edit did not match exactly and was matched as pi does (after
	// normalizing whitespace, quotes, dashes and Unicode forms); UIs can say so.
	FuzzyMatch bool `json:"fuzzyMatch,omitempty"`
}

// Edit returns the edit tool.
func Edit(opts Options) contract.Tool {
	spec := contract.ToolSpec{Name: "edit", Description: editDescription, InputSchema: editSchema}
	return tool.New(spec, func(ctx context.Context, p editParams, tc *contract.ToolContext) (contract.ToolResult, error) {
		return runEdit(ctx, p, tc, opts)
	}).WithConcurrency(func(p editParams, tc *contract.ToolContext) contract.Concurrency {
		return keyedOnPath(tc, p.Path)
	})
}

func runEdit(ctx context.Context, p editParams, tc *contract.ToolContext, opts Options) (contract.ToolResult, error) {
	t, err := resolve(ctx, tc, p.Path)
	if err != nil {
		return tool.Fail(err.Error()), nil
	}
	if err := checkWritable(ctx, tc, t, opts.AllowWritesOutsideCWD); err != nil {
		return tool.Fail(err.Error()), nil
	}
	st, err := tc.Env.Stat(ctx, t.abs)
	switch {
	case err != nil:
		return tool.Fail(fmt.Sprintf("Cannot edit %s: %v", t.show, err)), nil
	case st == nil:
		return tool.Fail(fmt.Sprintf("File not found: %s. To create a new file, use write.", t.show)), nil
	case st.Type != contract.TypeFile:
		return tool.Fail(fmt.Sprintf("%s is not a regular file.", t.show)), nil
	case st.Size > editMaxBytes:
		return tool.Fail(fmt.Sprintf("%s is %d bytes; edit handles files up to %d bytes. Use bash for bulk changes.", t.show, st.Size, editMaxBytes)), nil
	}
	// Editing a file never read in this session is allowed: exact matching already guards
	// against unseen content (D-011). A file changed since it was read is not.
	if msg := freshnessError(ctx, tc, t, true); msg != "" {
		return tool.Fail(msg), nil
	}
	original, err := tc.Env.ReadFile(ctx, t.abs)
	if err != nil {
		return tool.Fail(fmt.Sprintf("Cannot read %s: %v", t.show, err)), nil
	}
	if bytes.IndexByte(original[:min(len(original), sniffBytes)], 0) >= 0 {
		return tool.Fail(fmt.Sprintf("%s appears to be a binary file; edit works on text files only.", t.show)), nil
	}

	edits := make([]textedit.Edit, len(p.Edits))
	for i, e := range p.Edits {
		edits[i] = textedit.Edit{OldText: e.OldText, NewText: e.NewText, ReplaceAll: e.ReplaceAll}
	}
	res, err := textedit.Apply(original, edits)
	if err != nil {
		return tool.Fail(editFailure(t, original, edits, err)), nil
	}
	if err := tc.Env.WriteFile(ctx, t.abs, res.Content, contract.WriteOptions{Atomic: true}); err != nil {
		return tool.Fail(fmt.Sprintf("Cannot write %s: %v", t.show, err)), nil
	}
	if after, err := tc.Env.Stat(ctx, t.abs); err == nil && after != nil {
		recordFile(tc, t, after, execenv.DigestBytes(res.Content))
	}
	diff, cut := unifiedDiff(t.show, original, res.Content)
	plural := "s"
	if res.Replacements == 1 {
		plural = ""
	}
	text := fmt.Sprintf("Edited %s: %d replacement%s, first change at line %d.", t.show, res.Replacements, plural, res.FirstChangedLine)
	if res.Fuzzy {
		text += " The text matched after ignoring whitespace, quote, dash and Unicode-form differences, and the lines it touches were rewritten with plain characters; check the diff."
	}
	return tool.WithDetails(tool.Text(text), EditDetails{
		Path: t.show, Diff: diff, DiffTruncated: cut, FirstChangedLine: res.FirstChangedLine, Replacements: res.Replacements, FuzzyMatch: res.Fuzzy,
	}), nil
}

// editFailure turns an Apply error into a model-facing message, with a hint for misses.
func editFailure(t target, original []byte, edits []textedit.Edit, err error) string {
	var te *textedit.Error
	if !errors.As(err, &te) {
		return fmt.Sprintf("Cannot edit %s: %v", t.show, err)
	}
	msg := fmt.Sprintf("No changes were made to %s. %s", t.show, te.Error())
	if te.Kind == textedit.ErrNotFound {
		if hint := textedit.Hint(original, edits[te.Edit].OldText); hint != "" {
			msg += "\n" + hint
		} else {
			msg += " Read the file again to see its current content."
		}
	}
	return msg
}
