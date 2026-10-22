package headless

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/prompt"
	"github.com/sreevatsansridhar/larp/core/session"
	"github.com/sreevatsansridhar/larp/core/tool"
	"github.com/sreevatsansridhar/larp/core/tool/builtin"
)

// DefaultMaxTurns is used when TaskOptions.MaxTurns is 0.
const DefaultMaxTurns = 50

// ReadOnlyTools returns the built-in tools that never modify anything (read, grep, find,
// ls), for TaskOptions.Tools.
func ReadOnlyTools() []contract.Tool { return builtin.ReadOnly() }

// RunTask runs one task to completion without a UI and reports what happened. It never
// returns an error: failures are reported through TaskResult.EndReason and Error.
func RunTask(ctx context.Context, opts contract.TaskOptions) contract.TaskResult {
	start := time.Now()
	res := contract.TaskResult{Events: []contract.Event{}, Messages: contract.Messages{}}
	fail := func(err error) contract.TaskResult {
		res.EndReason, res.Error = contract.EndError, err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res
	}
	if err := validate(opts); err != nil {
		return fail(err)
	}
	env := opts.Env
	if env == nil {
		local, err := execenv.NewLocal(opts.CWD)
		if err != nil {
			return fail(err)
		}
		env = local
	}
	tools := opts.Tools
	if tools == nil {
		tools = builtin.All(builtin.Options{})
	}
	reg, err := tool.NewRegistry(tools...)
	if err != nil {
		return fail(fmt.Errorf("tools: %w", err))
	}
	maxTurns := opts.MaxTurns
	if maxTurns <= 0 {
		maxTurns = DefaultMaxTurns
	}
	// Repository AGENTS.md files are included; the global one is not, so a benchmark run
	// does not depend on the machine it runs on.
	system := prompt.NewCache(prompt.Options{Base: opts.SystemPrompt, Warn: func(msg string) {
		if opts.Logger != nil {
			opts.Logger.Warn(msg)
		}
	}})
	var sess contract.Session
	if opts.Persist {
		home, err := session.DefaultHome()
		if err != nil {
			return fail(err)
		}
		sess, err = session.NewJSONL(home, session.Options{}).Create(ctx, contract.CreateOptions{CWD: env.CWD()})
		if err != nil {
			return fail(err)
		}
		res.SessionID = sess.Header().ID
	}
	a, err := agent.New(agent.Options{
		Provider: opts.Provider, Tools: reg, Env: env, Files: execenv.NewTracker(), CWD: env.CWD(), Session: sess,
		SystemBuilder: system.Build, MaxTurns: maxTurns, Logger: opts.Logger,
	})
	if err != nil {
		return fail(err)
	}
	defer a.Close()

	a.Subscribe(func(e contract.Event) {
		res.Events = append(res.Events, e) // subscribers run one at a time, in order
		if _, ok := e.(*contract.ToolExecutionStart); ok {
			res.ToolCallCount++
		}
		if opts.OnEvent != nil {
			opts.OnEvent(e)
		}
	})

	runCtx := ctx
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	var content contract.Blocks
	if opts.Prompt != "" {
		content = append(content, &contract.TextBlock{Text: opts.Prompt})
	}
	for _, img := range opts.Images {
		content = append(content, img)
	}
	r, err := a.Prompt(runCtx, content)
	if err != nil {
		return fail(err)
	}
	out := r.Wait()

	res.FinalMessage, res.Usage, res.Messages = out.FinalMessage, out.Usage, a.Messages()
	res.EndReason = out.Reason
	if out.Reason == contract.EndAborted && errors.Is(context.Cause(runCtx), context.DeadlineExceeded) && ctx.Err() == nil {
		res.EndReason = contract.EndTimeout
	}
	if out.Err != nil && out.Reason == contract.EndError {
		res.Error = out.Err.Error()
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res
}

func validate(opts contract.TaskOptions) error {
	switch {
	case opts.Provider == nil:
		return errors.New("TaskOptions.Provider is required")
	case opts.CWD == "" && opts.Env == nil:
		return errors.New("TaskOptions.CWD is required")
	case opts.Prompt == "" && len(opts.Images) == 0:
		return errors.New("TaskOptions.Prompt is empty")
	case len(opts.Extensions) > 0:
		return errors.New("TaskOptions.Extensions is not supported yet (extensions land in CORE-045)")
	}
	return nil
}
