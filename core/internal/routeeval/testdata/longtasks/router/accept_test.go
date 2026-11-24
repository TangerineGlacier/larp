package router

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestAcceptance(t *testing.T) {
	r := New()
	var order []string
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { order = append(order, "outer"); next.ServeHTTP(w, q) })
	})
	r.Handle("GET", "/files/*path", http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		_, _ = io.WriteString(w, "file "+Param(q, "path"))
	}))
	r.Handle("GET", "/files/readme", echo("readme"))
	r.Handle("GET", "/users/:id", echo("show"))
	r.Handle("DELETE", "/users/:id", echo("delete"))
	r.Handle("PUT", "/users/:id", echo("put"))
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { order = append(order, "inner"); next.ServeHTTP(w, q) })
	})

	for _, c := range []struct{ method, path, want string }{
		{"GET", "/files/a/b.txt", "file a/b.txt"},
		{"GET", "/files/x", "file x"},
		{"GET", "/files/readme", "readme id="},
		{"GET", "/users/7/", "show id=7"},
	} {
		code, body := serve(r, c.method, c.path)
		if code != 200 || body != c.want {
			t.Errorf("%s %s = %d %q, want %q", c.method, c.path, code, body, c.want)
		}
	}
	if code, _ := serve(r, "GET", "/files"); code != 404 {
		t.Errorf("GET /files = %d, want 404 (a catch-all needs a segment)", code)
	}
	if !slices.Equal(order[:2], []string{"outer", "inner"}) {
		t.Errorf("middleware order %v", order)
	}

	order = nil
	rec := newRec()
	r.ServeHTTP(rec, req("POST", "/users/7"))
	if rec.code != 405 || rec.h.Get("Allow") != "DELETE, GET, PUT" {
		t.Errorf("POST /users/7 = %d, Allow %q", rec.code, rec.h.Get("Allow"))
	}
	if code, _ := serve(r, "GET", "/nothing"); code != 404 || len(order) != 0 {
		t.Errorf("GET /nothing = %d, middleware ran %v", code, order)
	}

	want := []string{"GET /files/*path", "GET /files/readme", "DELETE /users/:id", "GET /users/:id", "PUT /users/:id"}
	if got := r.Routes(); !slices.Equal(got, want) {
		t.Errorf("Routes = %q, want %q", got, want)
	}
	defer func() {
		if recover() == nil {
			t.Error("registering GET /users/:id twice did not panic")
		}
	}()
	r.Handle("GET", "/users/:id", echo("again"))
}

type rec struct {
	h    http.Header
	code int
	b    strings.Builder
}

func newRec() *rec                         { return &rec{h: http.Header{}, code: 200} }
func (r *rec) Header() http.Header         { return r.h }
func (r *rec) Write(p []byte) (int, error) { return r.b.Write(p) }
func (r *rec) WriteHeader(code int)        { r.code = code }
func req(method, path string) *http.Request {
	q, _ := http.NewRequest(method, "http://x"+path, nil)
	return q
}
