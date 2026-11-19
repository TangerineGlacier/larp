// Package decisionlog records every decision of the decision layer in the session itself
// (PLAN D0). A decision is a *contract.CustomEntry with customType "larp.decision", so it is
// stored, branched, forked and replayed with the session, and pi ignores it. What happened
// afterwards (the tool call failed, the user overrode an ask, the escalated turn passed) is a
// second entry, customType "larp.decision.outcome", that points at the decision, because
// session entries are never rewritten.
//
// Log writes both kinds. Read gathers them back from a session's entries, and WriteJSONL
// exports them for analysis (larp decisions <session>).
package decisionlog
