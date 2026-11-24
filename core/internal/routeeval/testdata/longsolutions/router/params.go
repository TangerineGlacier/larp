package router

import (
	"net/http"
	"strings"
)

type paramsKey struct{}

func match(pattern, path []string) (map[string]string, bool) {
	params := map[string]string{}
	for i, p := range pattern {
		if strings.HasPrefix(p, "*") && i == len(pattern)-1 {
			if len(path) <= i {
				return nil, false
			}
			params[p[1:]] = strings.Join(path[i:], "/")
			return params, true
		}
		if i >= len(path) {
			return nil, false
		}
		if strings.HasPrefix(p, ":") {
			if path[i] == "" {
				return nil, false
			}
			params[p[1:]] = path[i]
			continue
		}
		if p != path[i] {
			return nil, false
		}
	}
	return params, len(pattern) == len(path)
}

// Param returns the value of the path parameter name of the matched route.
func Param(r *http.Request, name string) string {
	params, _ := r.Context().Value(paramsKey{}).(map[string]string)
	return params[name]
}
