package console

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ykgo.local/core/internal/store"
)

func TestBoundaryBeforeDB(t *testing.T) {
	t.Setenv("YK_ORIGINS", "http://127.0.0.1:5173")
	mux := http.NewServeMux()
	if err := (Console{}).Setup("", mux, &store.Stores{}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		cookie, origin string
		expect         int
	}{
		{"", "", 403}, {"", "http://127.0.0.1:5173", 503},
		{"console_session=a; console_session=b", "http://127.0.0.1:5173", 401},
		{"console_csrf=x; console_csrf=y", "http://127.0.0.1:5173", 403},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"password":"not-a-log-field"}`))
		r.Header.Set("Cookie", x.cookie)
		r.Header.Set("Origin", x.origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var body object
		if w.Code != x.expect || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["ok"] != false || strings.Contains(w.Body.String(), "not-a-log-field") {
			t.Fatal(w.Code)
		}
	}
}

func TestPasswordProfile(t *testing.T) {
	p := secret()
	a := hashPassword(p)
	if !verify(p, a) || verify(p+"x", a) || verify(p, "bad") || !strings.HasPrefix(a, profile) {
		t.Fatal("password profile")
	}
}

func TestImageFormatAndLimits(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sanitize(b.Bytes(), "image/webp", 1<<20); err == nil {
		t.Fatal("format mismatch accepted")
	}
	if _, err := sanitize(b.Bytes(), "image/jpeg", 1); err == nil {
		t.Fatal("large output accepted")
	}
}
