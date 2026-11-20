// Package permission decides whether a tool call may run, before it does: permission modes,
// hard deny rules that always apply, allow rules, and "allow always" grants (CORE-101, D-081).
// It is the deterministic gate under auto mode; the classifier of CORE-102 is never the only
// gate.
//
// The layer is an extension (Layer) whose BeforeToolCall hook checks each call in this order:
//
//  1. Hard deny: built-in rules for catastrophic commands (recursive removal of the root, the
//     home directory or the working directory, force pushes, hard resets, disk formatting,
//     shutdown), writes outside the working directory, and the deny rules of the user's and
//     the project's settings. They apply in every mode, "off" included, and the call is
//     blocked with a reason the model can act on.
//  2. Allow: the session's grants, the allow rules of the user's settings, and the built-in
//     rules for reads (read, grep, find and ls inside the working directory, and read-only
//     shell commands). A shell command is allowed only when every simple command in it is.
//  3. The mode: "off" lets the call run, "ask" asks the user (BeforeDecision.Ask), and "auto"
//     asks the classifier first (Options.Auto) and asks the user when there is none.
//
// Shell commands are understood through internal/bashparse, so quoting, wrappers such as sudo,
// a cd earlier in the line and commands inside $(...) do not hide what runs; a command that
// cannot be analysed is never allowed by a rule.
package permission
