package prompt_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/execenv"
	"github.com/sreevatsansridhar/larp/core/prompt"
)

// The agent rebuilds the prompt before every request; the cache makes that cheap.
func ExampleCache() {
	dir, _ := os.MkdirTemp("", "larp-prompt-*")
	defer os.RemoveAll(dir)
	_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Use tabs.\n"), 0o644)
	env, _ := execenv.NewLocal(dir)

	cache := prompt.NewCache(prompt.Options{Base: "You are a careful coding agent."})
	// agent.Options{SystemBuilder: cache.Build, ...} in practice.
	parts, _ := cache.Build(context.Background(), contract.PromptContext{CWD: env.CWD(), Env: env})
	for _, p := range parts {
		if p.ID == "agents:"+filepath.Join(env.CWD(), "AGENTS.md") {
			p.ID = "agents:AGENTS.md" // the temp dir differs per run
		}
		fmt.Println(p.ID)
	}
	// Output:
	// base
	// agents:AGENTS.md
	// env
}
