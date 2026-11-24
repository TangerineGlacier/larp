// Package router is a small HTTP request router with path parameters.
package router

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

type route struct {
	method  string
	pattern string
	segs    []string
	handler http.Handler
}

// Router dispatches requests to routes. It implements http.Handler.
type Router struct {
	routes []*route
	mws    []func(http.Handler) http.Handler
	// NotFound handles requests that match no route; nil means http.NotFound.
	NotFound http.Handler
}

// New returns an empty router.
func New() *Router { return &Router{} }

// Handle registers h for method and pattern.
func (r *Router) Handle(method, pattern string, h http.Handler) {
	if !strings.HasPrefix(pattern, "/") {
		panic(fmt.Sprintf("router: pattern %q does not start with /", pattern))
	}
	for _, rt := range r.routes {
		if rt.method == method && rt.pattern == pattern {
			panic(fmt.Sprintf("router: %s %s registered twice", method, pattern))
		}
	}
	r.routes = append(r.routes, &route{method: method, pattern: pattern, segs: segments(pattern), handler: h})
}

// HandleFunc registers a handler function.
func (r *Router) HandleFunc(method, pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.Handle(method, pattern, http.HandlerFunc(h))
}

// Use adds middleware.
func (r *Router) Use(mw ...func(http.Handler) http.Handler) { r.mws = append(r.mws, mw...) }

// Routes lists the routes.
func (r *Router) Routes() []string {
	rts := append([]*route(nil), r.routes...)
	sort.Slice(rts, func(i, j int) bool {
		if rts[i].pattern != rts[j].pattern {
			return rts[i].pattern < rts[j].pattern
		}
		return rts[i].method < rts[j].method
	})
	out := make([]string, len(rts))
	for i, rt := range rts {
		out[i] = rt.method + " " + rt.pattern
	}
	return out
}

func segments(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// rank orders matches: fixed segments beat parameters, which beat a catch-all.
func rank(segs []string) int {
	n := 0
	for _, s := range segs {
		switch {
		case strings.HasPrefix(s, "*"):
			n += 2
		case strings.HasPrefix(s, ":"):
			n++
		}
	}
	return n
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	segs := segments(req.URL.Path)
	var best *route
	var bestParams map[string]string
	allowed := map[string]bool{}
	for _, rt := range r.routes {
		params, ok := match(rt.segs, segs)
		if !ok {
			continue
		}
		if rt.method != req.Method {
			allowed[rt.method] = true
			continue
		}
		if best == nil || rank(rt.segs) < rank(best.segs) {
			best, bestParams = rt, params
		}
	}
	if best == nil {
		if len(allowed) > 0 {
			var ms []string
			for m := range allowed {
				ms = append(ms, m)
			}
			sort.Strings(ms)
			w.Header().Set("Allow", strings.Join(ms, ", "))
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		nf := r.NotFound
		if nf == nil {
			nf = http.NotFoundHandler()
		}
		nf.ServeHTTP(w, req)
		return
	}
	if len(bestParams) > 0 {
		req = req.WithContext(context.WithValue(req.Context(), paramsKey{}, bestParams))
	}
	h := best.handler
	for i := len(r.mws) - 1; i >= 0; i-- {
		h = r.mws[i](h)
	}
	h.ServeHTTP(w, req)
}
