package builtin

import (
	"context"
	"fmt"
	"sync"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/internal/toolbin"
)

// bins finds ripgrep for the local machine, downloading the pinned release when none is installed
// (D-059). Tests replace it.
var bins = &toolbin.Manager{}

// warned remembers which tools already reported a failed lookup, so each is reported once per process.
var warned sync.Map

// resolveBinary returns the path of tool t for the environment, or ok=false when the Go backend
// should search instead.
//
// A binary on the environment's own PATH always wins; this is how a Docker environment uses the binaries
// inside its container (put rg and fd there, or on the image's PATH). On the local machine a pinned,
// checksum-verified release is downloaded into $LARP_HOME/bin when none is installed, unless
// LARP_NO_DOWNLOAD is set. Any failure falls back to the Go backend and is reported once per process
// as a progress update of the tool call that hit it.
func resolveBinary(ctx context.Context, tc *contract.ToolContext, t toolbin.Tool) (path string, ok bool) {
	for _, name := range t.System {
		if p, err := tc.Env.LookPath(name); err == nil {
			return p, true
		}
	}
	if _, local := tc.Env.(*execenv.Local); !local {
		return "", false // a remote environment has what it has; no download from here
	}
	p, err := bins.Ensure(ctx, t)
	if err == nil {
		return p, true
	}
	if _, already := warned.LoadOrStore(t.Name, true); !already && tc.Update != nil && ctx.Err() == nil {
		tc.Update(contract.ToolUpdate{Kind: contract.UpdateProgress, Message: fmt.Sprintf(
			"%s is not available (%v); searching with the built-in Go backend instead, which is slower on large trees.", t.Name, err)})
	}
	return "", false
}
