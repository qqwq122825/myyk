package console

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func privateInstallDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInstallTokenPrivateAndPersistent(t *testing.T) {
	dir := privateInstallDir(t)
	if err := ensureInstallToken(dir); err != nil {
		t.Fatal(err)
	}
	first, err := readInstallToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = ensureInstallToken(dir); err != nil {
		t.Fatal(err)
	}
	second, _ := readInstallToken(dir)
	if first != second {
		t.Fatal("access credential changed on restart")
	}
	p := filepath.Join(dir, installTokenName)
	if err = os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = readInstallToken(dir); err == nil {
		t.Fatal("accepted a public access file")
	}
	if err = ensureInstallToken(dir); err == nil {
		t.Fatal("replaced an unsafe existing file")
	}
}

func TestInstallTokenRejectsSymlink(t *testing.T) {
	dir := privateInstallDir(t)
	other := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(other, []byte(secret()+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, installTokenName)); err != nil {
		t.Fatal(err)
	}
	if err := ensureInstallToken(dir); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestBootstrapInstallerAuthentication(t *testing.T) {
	dir := privateInstallDir(t)
	if err := ensureInstallToken(dir); err != nil {
		t.Fatal(err)
	}
	token, _ := readInstallToken(dir)
	h := installer{dir: dir, bootstrapToken: true}
	for _, tc := range []struct {
		name, user, password string
		allowed              bool
	}{
		{"missing", "", "", false}, {"wrong token", "install", "incorrect", false},
		{"wrong user", "admin", token, false}, {"correct", "install", token, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "https://example.invalid/install", nil)
			if tc.user != "" {
				r.SetBasicAuth(tc.user, tc.password)
			}
			w := httptest.NewRecorder()
			if got := h.authorizeBootstrap(w, r, installView{}); got != tc.allowed {
				t.Fatal("wrong access result")
			}
			if !tc.allowed && (w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" || strings.Contains(w.Body.String(), "<form")) {
				t.Fatalf("unsafe unauthenticated response %d", w.Code)
			}
			if strings.Contains(w.Body.String(), token) {
				t.Fatal("access credential reflected")
			}
		})
	}
}

func TestBootstrapInstalledStatusDoesNotReopenSetup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "install.lock"), []byte("state=ready\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := installer{dir: dir, host: "example.invalid", origin: "https://example.invalid", bootstrapToken: true}
	for _, method := range []string{"GET", "POST"} {
		r := httptest.NewRequest(method, h.origin+"/install", strings.NewReader("username=attacker&password=unused"))
		r.RemoteAddr = "127.0.0.1:4100"
		r.Header.Set("X-YK-Install-Access", "bootstrap-token")
		if method == "POST" {
			r.Header.Set("Origin", h.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 200
		if method == "POST" {
			want = 409
		}
		if w.Code != want || !strings.Contains(w.Body.String(), "系统已安装") || strings.Contains(w.Body.String(), "<form") {
			t.Fatalf("method=%s code=%d", method, w.Code)
		}
		if _, err := os.Stat(filepath.Join(dir, installTokenName)); !os.IsNotExist(err) {
			t.Fatal("locked status created a bootstrap credential")
		}
	}
}

func TestStandaloneHTTPSProxyNeedsNoCustomNginxMarker(t *testing.T) {
	dir := privateInstallDir(t)
	if err := os.WriteFile(filepath.Join(dir, "install.lock"), []byte("state=ready\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h := installer{dir: dir, host: "example.invalid", origin: "https://example.invalid", standalone: true, bootstrapToken: true}
	for _, tc := range []struct {
		peer string
		want int
	}{{"127.0.0.1:4100", 200}, {"192.0.2.1:4100", 404}} {
		r := httptest.NewRequest("GET", h.origin+"/install", nil)
		r.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("peer=%s code=%d", tc.peer, w.Code)
		}
	}
}
