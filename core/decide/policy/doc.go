// Package policy loads hooks.json, the policy file of the decision layer (PLAN D0): for each
// decision hook, its mode, the classifier backends to try in order (tiers), the confidence
// floors between tiers, named thresholds and a timeout.
//
// Two files are read, $LARP_HOME/hooks.json and <project>/.larp/hooks.json, over built-in
// defaults. Backends are defined in settings.json (decide.backends); the policy file names them
// and holds no URLs or keys. A project file may only make policy stricter than the user's
// file; a looser value is ignored with a warning, because a repository must not be able to
// switch off the checks its user turned on.
//
// The package imports nothing from larp, so every decision package can use it.
package policy
