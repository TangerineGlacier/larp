package builtin

import (
	"regexp"

	"github.com/TangerineGlacier/larp/core/internal/bashparse"
)

// failureLine matches a line a failing build, test run or program prints: Go's FAIL and panic, pytest, Rust,
// npm, make, Python's traceback, a jest summary. It is only looked for when a pipe hid the exit status
// (pipeMasksFailure), and its only effect is a note to the model, so a false match costs one line.
var failureLine = regexp.MustCompile(`(?m)^(` +
	`--- FAIL\b|FAIL\b|FAILED\b|panic: |Traceback \(most recent call last\)|npm ERR!|make(\[\d+\])?: \*\*\*|` +
	`error(\[E\d+\])?: |fatal: |Error: |test result: FAILED|Tests?:\s+.*\b\d+ failed|=+ .*\b\d+ failed|\d+ (failed|failing)\b)`)

// pipeMasksFailure reports whether a command that exited 0 ran a pipeline whose output looks like an earlier
// stage failed. The shell reports the last stage's status, so `go test ./... | tail` prints FAIL lines and
// exits 0 (ISSUES.md #21). Changing the shell's pipefail setting is not an answer: `cmd | head` would then
// fail with SIGPIPE whenever head stops reading first.
func pipeMasksFailure(command, output string, exitCode int) bool {
	if exitCode != 0 || !failureLine.MatchString(output) {
		return false
	}
	a := bashparse.Analyze(command)
	for _, c := range a.Commands {
		if c.InPipe {
			return true
		}
	}
	return false
}

// pipeNote is what the model is told when a pipe hid a failure.
const pipeNote = "Note: the exit code is that of the last command in the pipe, and the output looks like an earlier command failed. " +
	"Read the output, or rerun with `set -o pipefail;` in front."
