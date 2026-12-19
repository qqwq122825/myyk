package module

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGroupsPreservePathAndScope(t *testing.T) {
	mux := http.NewServeMux()
	root := NewRouter(mux)
	tag := func(value string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Order", w.Header().Get("Order")+value)
				next.ServeHTTP(w, r)
			})
		}
	}
	root.Use(tag("a"))
	group := root.Group("/api/").Group("/v1")
	group.Use(tag("b"))
	f := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.PathValue("id"))) }
	group.HandleFunc("POST /x/{id}", f)
	root.HandleFunc("POST /y/{id}", f)
	NewRouter(mux).HandleFunc("POST /z/{id}", f)
	for path, order := range map[string]string{"/api/v1/x/42": "ab", "/y/42": "a", "/z/42": ""} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		if w.Code != 200 || w.Body.String() != "42" || w.Header().Get("Order") != order {
			t.Fatal(path, w)
		}
	}
}
