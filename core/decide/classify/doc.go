// Package classify holds the classifier backends of the decision layer (PLAN D0) and the
// tiered classifier that combines them. Every backend implements contract.Classifier:
//
//   - SystemOne speaks the TypeSafe /v1/systemone wire format, so any compatible
//     decision-model server can answer (CORE-090).
//   - Chat asks a registered chat model to answer as JSON, for machines with no decision
//     model server (CORE-091). Its probabilities are uncalibrated.
//   - Tiered runs backends in order and sends a question to the next tier when the answer's
//     confidence is below the tier's floor (CORE-092).
//
// Backends are named in settings.json under decide.backends (BackendConfig); the policy file
// refers to them by name only. Open turns a BackendConfig into a classifier. WithTimeout gives
// any backend a per-call timeout. Nothing here imports settings: the binaries read the
// settings and pass the configuration in.
//
// Errors are *contract.ProviderError values with the same codes as bifrostx (auth, rate
// limit, overloaded, invalid request, network). A timeout is a retryable network error.
// Cancelling the context returns an error that wraps ctx.Err().
package classify
