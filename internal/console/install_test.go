package console

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallerAccess(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "install.lock"), []byte("state=ready\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer   string
		optIn, proxy bool
		want         int
	}{
		{"old server", "127.0.0.1:4100", false, true, 404},
		{"missing restricted location", "127.0.0.1:4100", true, false, 404},
		{"not loopback", "192.0.2.1:4100", true, true, 404},
		{"restricted location", "127.0.0.1:4100", true, true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := installer{dir: dir, host: "example.invalid", origin: "https://example.invalid", restrictedProxy: tc.optIn}
			req := httptest.NewRequest("GET", h.origin+"/install?step=admin", nil)
			req.RemoteAddr = tc.peer
			if tc.proxy {
				req.Header.Set("X-YK-Install-Access", "restricted")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want || strings.Contains(w.Body.String(), "<form") ||
				(tc.want == 200 && !strings.Contains(w.Body.String(), "系统已安装")) {
				t.Fatalf("unexpected installer response: %d", w.Code)
			}
		})
	}
}
