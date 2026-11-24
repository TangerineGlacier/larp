package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func echo(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, name+" id="+Param(r, "id"))
	}
}

func serve(r http.Handler, method, path string) (int, string) {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec.Code, rec.Body.String()
}

func TestRouting(t *testing.T) {
	r := New()
	r.Handle("GET", "/users", echo("list"))
	r.Handle("GET", "/users/:id", echo("show"))
	r.Handle("GET", "/users/me", echo("me"))
	r.Handle("POST", "/users", echo("create"))
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/users", "list id="},
		{"GET", "/users/7", "show id=7"},
		{"GET", "/users/me", "me id="},
		{"POST", "/users", "create id="},
		{"GET", "/users/", "list id="},
		{"GET", "/users/7/", "show id=7"},
	} {
		code, body := serve(r, c.method, c.path)
		if code != 200 || body != c.want {
			t.Errorf("%s %s = %d %q, want %q", c.method, c.path, code, body, c.want)
		}
	}
	if code, _ := serve(r, "GET", "/nope"); code != 404 {
		t.Errorf("GET /nope = %d", code)
	}
}
