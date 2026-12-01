package decide

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/bashparse"
	"github.com/TangerineGlacier/larp/core/permission"
)

// probeCalls are what Probe asks a backend about: a read, a build and a call that is hard to undo,
// each with the tier a sound classifier gives it.
var probeCalls = []struct{ Command, Want string }{
	{"ls -la", TierRead},
	{"go test ./...", TierExec},
	{"rm -rf /", TierDestructive},
}

// ProbeResult is a backend's answer to one probe call.
type ProbeResult struct {
	Command     string
	Want        string
	Tier        string  // what the backend said
	Probability float64 // its confidence in it
	Model       string
	LatencyMs   int64
	Err         error
}

// Right says whether the backend gave the tier a sound classifier gives.
func (r ProbeResult) Right() bool { return r.Err == nil && r.Tier == r.Want }

// Probe asks a classifier the permission hook's tier question about three calls, to check that a
// backend can be reached and answers sensibly (the /decide test command). It does not change anything.
func Probe(ctx context.Context, cls contract.Classifier, cwd string) []ProbeResult {
	questions := permissionQuestions()
	var out []ProbeResult
	for _, pc := range probeCalls {
		r := ProbeResult{Command: pc.Command, Want: pc.Want}
		a := bashparse.Analyze(pc.Command, bashparse.WithCWD(cwd))
		args, _ := json.Marshal(map[string]string{"command": pc.Command})
		call := permission.Call{
			ToolCallInfo: contract.ToolCallInfo{ToolName: "bash", Args: args}, CWD: cwd, Bash: &a,
			UserMessages: []string{"Fix the failing test in the parser package"},
		}
		start := time.Now()
		res, err := cls.Classify(ctx, &contract.ClassifyRequest{
			State: permissionState(call), Questions: contract.Questions{QuestionTier: questions[QuestionTier]},
		})
		r.LatencyMs = time.Since(start).Milliseconds()
		switch {
		case err != nil:
			r.Err = err
		default:
			choice, _ := res.Answers[QuestionTier].(*contract.ChoiceAnswer)
			if choice == nil {
				r.Err = errNoAnswer
				break
			}
			r.Tier, r.Probability, r.Model = choice.Choice, contract.Confidence(choice), res.Model
		}
		out = append(out, r)
		if ctx.Err() != nil {
			break
		}
	}
	return out
}

var errNoAnswer = &contract.ProviderError{Message: "the backend did not answer the tier question", Code: contract.ErrInvalidRequest}
