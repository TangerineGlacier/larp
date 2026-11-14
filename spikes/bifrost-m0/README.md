# Bifrost spike (CORE-078, PLAN M0)

Throwaway. Checks that Bifrost streams Anthropic thinking (with its signature) and tool calls, replays the signed
thinking on the next turn, and stops when cancelled. Findings are in `DECISIONS.md`, D-061.

    cd spikes/bifrost-m0
    GOWORK=off go run .                                  # against the built-in fake Anthropic server
    GOWORK=off ANTHROPIC_API_KEY=sk-... go run . -model claude-sonnet-5-5   # against the real API

It is its own module, outside `go.work`, so Bifrost stays out of `core` until `bifrostx` (CORE-080).
