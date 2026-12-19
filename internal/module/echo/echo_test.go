package echo

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"ykgo.local/core/internal/module"
)

func TestRegistered(t *testing.T) {
	mods := module.Registered()
	if len(mods) != 1 || mods[0].Name() != "echo" || mods[0].Commands()[0] != "echo" {
		t.Fatal("registration")
	}
	mux := http.NewServeMux()
	mods[0].Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/echo?q=hello", nil))
	if w.Code != 200 || w.Body.String() != "hello" {
		t.Fatal(w.Code)
	}
	if err := mods[0].Jobs()[0].Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}
