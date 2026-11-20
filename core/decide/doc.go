// Package decide wires the decision layer (PLAN D0-D3) into an agent: it reads nothing and
// builds nothing by itself except classifiers. The binaries load the policy (decide/policy) and
// the classifier backends from settings, and pass them to Setup or Extension, as plain values,
// because nothing under decide/ may import settings.
//
// A decision hook is a small package (decide/permission, decide/route, …) that registers
// ordinary extension hooks (BeforeToolCall, PrepareRequest, FinishTurn, …), asks a classifier a
// question in each, and writes what it decided to the session and to the run's event stream
// through a decisionlog.Log. Setup gives each hook the pieces it needs (Deps), and enforces the
// policy's mode: a hook that is off is not built, and a hook in shadow mode must decide and
// log but return the zero verdict (Deps.Policy.Acts reports which).
//
// A decision backend that is down never fails a run. Backends are opened when first needed;
// one that cannot be opened (a missing key, an unknown provider) or that fails when asked
// shows up as a failed classification, and the hook falls back to its no-decision behaviour
// and records the error.
package decide
