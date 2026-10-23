package execenv

import "strings"

// trimWindowsPrefix turns Win32 extended-length paths into their ordinary form:
// `\\?\C:\x` becomes `C:\x` and `\\?\UNC\server\share\x` becomes `\\server\share\x`.
// Go adds the prefix itself when a path is too long, so callers never need it, and
// comparing a prefixed path with a plain one (is it inside the working directory?)
// would otherwise fail. Other paths are returned unchanged.
func trimWindowsPrefix(p string) string {
	for _, pre := range []string{`\\?\`, `//?/`} {
		rest, ok := strings.CutPrefix(p, pre)
		if !ok {
			continue
		}
		if len(rest) >= 4 && (strings.EqualFold(rest[:4], `UNC\`) || strings.EqualFold(rest[:4], "UNC/")) {
			return `\\` + rest[4:]
		}
		if len(rest) >= 2 && rest[1] == ':' {
			return rest
		}
	}
	return p
}
