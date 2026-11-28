package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/prompt"
)

// cmdLarp asks the model to write the project's AGENTS.md (TUI-031, larp's /init): explore the
// repository read-only, then write a short file specific to it, or improve the one there. args are
// the person's notes. The write goes through the permission layer like any other, and the file is
// part of the system prompt from the next run on (the prompt cache notices it).
func (m *tuiModel) cmdLarp(args string) tea.Cmd {
	if m.running {
		m.fail("/larp can run once the agent is idle (esc aborts)")
		return nil
	}
	if m.bash != nil {
		m.fail("a shell command is still running (esc stops it)")
		return nil
	}
	// The file goes in the working directory: at the repository root that is the root, and in a
	// subdirectory it is that part's own file (read with the root's), where larp may write by
	// default (writes outside the working directory are refused unless settings allow them).
	cwd, root := filepath.Clean(m.cwd()), m.projectRoot()
	m.sendPrompt(larpPrompt(cwd, root, m.existingContextFile(cwd), args))
	if m.running {
		return m.spin.Tick
	}
	return nil
}

// projectRoot is the repository the working directory is in: the nearest directory up from it
// with a .git, else the working directory (as the system prompt finds context files).
func (m *tuiModel) projectRoot() string {
	cwd := filepath.Clean(m.cwd())
	for dir := cwd; ; dir = filepath.Dir(dir) {
		if st, _ := m.env.Stat(m.ctx, filepath.Join(dir, ".git")); st != nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			return cwd
		}
	}
}

// existingContextFile is dir's AGENTS.md, else its CLAUDE.md (the names larp reads), or "".
func (m *tuiModel) existingContextFile(dir string) string {
	for _, name := range prompt.DefaultContextFileNames {
		p := filepath.Join(dir, name)
		if st, _ := m.env.Stat(m.ctx, p); st != nil && st.Type == contract.TypeFile {
			return p
		}
	}
	return ""
}

// larpPrompt is /larp's request to the model: the file for dir, in the repository at root
// (the same directory at the repository's top), improving existing when there is one.
func larpPrompt(dir, root, existing, notes string) string {
	var b strings.Builder
	file := filepath.Join(dir, prompt.ContextFileName)
	if existing != "" {
		file = existing
	}
	what := "this repository (" + dir + ")"
	if root != dir {
		what = fmt.Sprintf("%s, a part of the repository at %s (the root's own instructions file, if it has one, is read too: do not repeat it; explore this directory and what it uses)", dir, root)
	}
	verb := "Write"
	if existing != "" {
		verb = "Improve"
	}
	fmt.Fprintf(&b, "%s %s, the instructions file for coding agents working in %s.\n\n", verb, file, what)
	b.WriteString(`It is read into the system prompt of every agent session here, so write for a capable engineer who is new to this codebase.

First explore, read-only: the README, build and dependency files (go.mod, package.json, Makefile, pyproject.toml, Cargo.toml and the like), CI configuration, lint and formatter configuration, and the main source directories. Do not change anything while exploring.

Then write the file. Keep it short, under about 150 lines, and specific to this repository: leave out general advice any engineer already knows. Include what applies:
- what the project is, in two or three sentences
- how to build, test (everything, and a single test), lint and format, with commands that work as written
- the layout: the main directories and what lives in each
- conventions a newcomer would trip on: style beyond the formatter, naming, error handling, architecture rules, how commits and changelogs are written
- anything surprising: generated files not to edit, required environment variables, slow or flaky tests

Do not invent commands or facts you did not see in the repository.`)
	if existing != "" {
		b.WriteString("\n\nRead the existing file first. Keep what is correct and still useful, fix what is wrong or out of date, add what is missing, and keep its structure unless it is unclear. Edit that file; do not create a second one.")
	}
	if notes = strings.TrimSpace(notes); notes != "" {
		b.WriteString("\n\nNotes from the user: " + notes)
	}
	return b.String()
}
