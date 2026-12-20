package panelui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPendingRootRedirectsButUnknownPathsDoNot(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, true)
	for _, tc := range []struct {
		path string
		want int
	}{{"/", 307}, {"/unknown", 404}, {"/.git/config", 404}, {"/device/not-a-route", 404}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s=%d", tc.path, w.Code)
		}
	}
}
