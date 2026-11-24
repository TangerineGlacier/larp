// Package router is a small HTTP request router with path parameters:
//
//	r := router.New()
//	r.Handle("GET", "/users/:id", showUser)
//	http.ListenAndServe(":8080", r)
//
// A pattern is a slash-separated path. A segment starting with ':' matches any one segment
// and is available to the handler through Param. A trailing slash in the request path is
// ignored, so /users/7/ matches /users/:id.
package router

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// route is one registered handler.
type route struct {
	method  string
	pattern string
	segs    []string
	handler http.Handler
}

// Router dispatches requests to the handler of the first matching route, in the order the
// routes were registered, except that a route with no parameters wins over one with
// parameters. It implements http.Handler.
type Router struct {
	routes []*route
	// NotFound handles requests that match no route; nil means http.NotFound.
	NotFound http.Handler
}

// New returns an empty router.
func New() *Router { return &Router{} }

// Handle registers h for method and pattern. The pattern must start with '/'.
func (r *Router) Handle(method, pattern string, h http.Handler) {
	if !strings.HasPrefix(pattern, "/") {
		panic(fmt.Sprintf("router: pattern %q does not start with /", pattern))
	}
	r.routes = append(r.routes, &route{method: method, pattern: pattern, segs: segments(pattern), handler: h})
}

// HandleFunc registers a handler function.
func (r *Router) HandleFunc(method, pattern string, h func(http.ResponseWriter, *http.Request)) {
	r.Handle(method, pattern, http.HandlerFunc(h))
}

// segments splits a path into its segments; "/" has none.
func segments(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	segs := segments(req.URL.Path)
	var best *route
	var bestParams map[string]string
	for _, rt := range r.routes {
		if rt.method != req.Method {
			continue
		}
		params, ok := match(rt.segs, segs)
		if !ok {
			continue
		}
		if best == nil || (len(bestParams) > 0 && len(params) == 0) {
			best, bestParams = rt, params
		}
	}
	if best == nil {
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
	best.handler.ServeHTTP(w, req)
}
