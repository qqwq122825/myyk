package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSite(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"index.html": "登录管理后台", "app.js": "/api/v1/auth/", "app.css": ".brand"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	h := site(dir)
	for _, c := range []struct {
		m, p string
		code int
		part string
	}{
		{"GET", "/", 200, "登录管理后台"}, {"HEAD", "/", 200, ""}, {"GET", "/ykgo/app.js", 200, "/api/v1/auth/"}, {"GET", "/ykgo/app.css", 200, ".brand"},
		{"GET", "/device?id=UI-PREVIEW-001", 200, "登录管理后台"}, {"HEAD", "/device?id=UI-PREVIEW-001", 200, ""}, {"POST", "/device", 405, ""},
		{"POST", "/", 405, ""}, {"GET", "/install", 404, ""}, {"GET", "/api/v1/users", 404, ""}, {"GET", "/ykgo/../main.go", 404, ""}, {"GET", "/ykgo-web", 404, ""}, {"GET", "/.git/config", 404, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.m, c.p, nil))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.part) || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("%s %s = %d", c.m, c.p, w.Code)
		}
		if strings.Contains(w.Header().Get("Content-Security-Policy"), "unsafe-inline") {
			t.Fatal("component styles must be shipped in the external stylesheet")
		}
	}
}
func TestRevisionSwitch(t *testing.T) {
	d := t.TempDir()
	link := filepath.Join(d, "live")
	h := site(link)
	for _, revision := range []string{"before", "after", "before"} {
		path := filepath.Join(d, revision)
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "index.html"), []byte(revision), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, link+".next"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(link+".next", link); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Body.String() != revision {
			t.Fatal("stale release")
		}
	}
}
