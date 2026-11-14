// Package bifrostx connects L.A.R.P. to model providers through Bifrost
// (github.com/maximhq/bifrost/core). It is the only package that imports Bifrost (D-061).
//
// Importing it registers one contract.Provider name per supported provider (see Providers),
// so a binary opens a model with contract.OpenProvider("anthropic", "claude-sonnet-5-5") after a
// blank import:
//
//	import _ "github.com/TangerineGlacier/larp/core/bifrostx"
//
// API keys come from the usual environment variables (ANTHROPIC_API_KEY, OPENAI_API_KEY, …),
// read when a request is made. New builds a Client with its own keys, endpoints and logger, for
// tests and for programs that do not want the registered default.
//
// Requests use Bifrost's chat API. The transcript's system messages are folded into one system
// prompt and the current tool set, as pi does for providers without mid-conversation system
// messages; thinking from another model is left out, because its signature is only valid for the
// model that produced it.
package bifrostx
