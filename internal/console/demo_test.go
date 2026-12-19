package console

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ykgo.local/core/internal/store"
)

func TestDemoBoundary(t *testing.T) {
	root := t.TempDir()
	if e := os.WriteFile(filepath.Join(root, "index.html"), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("YK_DEMO_UI", root)
	t.Setenv("YK_ORIGINS", "http://127.0.0.1:9180")
	c := Console{}
	if c.Setup("", http.NewServeMux(), &store.Stores{Schema: "ykgo"}) == nil {
		t.Fatal("demo on ordinary DB")
	}
	if prepareDemo(t.Context(), &store.Stores{Schema: "ykgo"}) == nil {
		t.Fatal("seed on ordinary DB")
	}
	mux := http.NewServeMux()
	if e := c.Setup("", mux, &store.Stores{Schema: demoSchema}); e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		method, path, cookie string
		status               int
	}{
		{"GET", "/", "", 200}, {"GET", "/device?id=DEMO-001", "", 200},
		{"GET", "/server.log", "", 404}, {"GET", "/.demo/pg", "", 404},
		{"POST", "/api/v1/client/register", "", 404}, {"POST", "/api/v1/enrollments", "", 404},
		{"POST", "/api/v1/devices/DEMO-001/support", "", 404},
		{"GET", "/api/v1/users", "ykdemo_console_session=one; ykdemo_console_session=two", 401},
		{"GET", "/api/v1/users", "console_session=one; console_session=two", 503},
	} {
		r := httptest.NewRequest(x.method, x.path, nil)
		r.Header.Set("Origin", "http://127.0.0.1:9180")
		r.Header.Set("Cookie", x.cookie)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != x.status {
			t.Fatalf("%s: %d, want %d", x.path, w.Code, x.status)
		}
	}
}

// Only scripts/compare.sh supplies an empty, private cluster. Never target .demo.
func TestDemoAccounts(t *testing.T) {
	dir := os.Getenv("YK_TEMP_TEST_CLUSTER")
	if dir == "" {
		t.Skip("requires scripts/compare.sh")
	}
	if !filepath.IsAbs(dir) || !strings.HasPrefix(filepath.Base(dir), "ykgo-test.") {
		t.Fatal("expected disposable cluster")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s, err := store.Open(ctx, "postgres://localhost:56071/postgres?host="+dir+"&sslmode=disable", "unix://"+dir+"/cache.sock", demoSchema)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var exists bool
	if err = s.DB.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_namespace WHERE nspname=$1)", demoSchema).Scan(&exists); err != nil || exists {
		t.Fatal("expected fresh demo schema")
	}
	c := Console{}
	if err = c.Setup("migrate", nil, s); err != nil {
		t.Fatal(err)
	}
	password := secret()
	if err = initAdmin(ctx, s, strings.NewReader(password)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = prepareDemo(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	t.Setenv("YK_ORIGINS", "http://127.0.0.1:9180")
	t.Setenv("YK_DEMO_UI", t.TempDir())
	if err = os.WriteFile(filepath.Join(os.Getenv("YK_DEMO_UI"), "index.html"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = c.Setup("", mux, s); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := srv.Client()
	client.Jar, _ = cookiejar.New(nil)
	var csrf string
	call := func(method, path string, body object, want int) any {
		b, _ := json.Marshal(body)
		req, e := http.NewRequestWithContext(ctx, method, srv.URL+"/api/v1/"+path, strings.NewReader(string(b)))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Origin", "http://127.0.0.1:9180")
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: %d want %d", method, path, resp.StatusCode, want)
		}
		if want == 204 {
			return nil
		}
		var out object
		if e = json.NewDecoder(resp.Body).Decode(&out); e != nil {
			t.Fatal(e)
		}
		return out["data"]
	}
	login := func(name string) string {
		v := call("POST", "auth/login", object{"username": name, "password": password}, 200).(object)
		csrf = v["csrfToken"].(string)
		return v["user"].(object)["id"].(string)
	}
	root := login("admin")
	if len(call("GET", "devices", nil, 200).([]any)) != 1 {
		t.Fatal("demo seed is not idempotent")
	}
	add := func(name, role, parent string, status int) any {
		return call("POST", "users", object{"username": name, "password": password, "parentId": parent, "role": role}, status)
	}
	m := add("demo.manager", "admin", root, 201).(object)
	if m["userQuota"] != float64(5) {
		t.Fatal("manager quota")
	}
	call("POST", "auth/logout", nil, 204)
	manager := login("demo.manager")
	call("GET", "devices/DEMO-001", nil, 404)
	for i := range 5 {
		add(fmt.Sprintf("demo.user%d", i), "user", manager, 201)
	}
	add("over.quota", "user", manager, 409)
	call("POST", "auth/logout", nil, 204)
	login("demo.user0")
	add("blocked", "user", manager, 403)
	if len(call("GET", "users", nil, 200).([]any)) != 1 {
		t.Fatal("user isolation")
	}
	call("POST", "auth/logout", nil, 204)
	t.Log("one fixture; manager + 5 children; over quota 409; out of scope 404; ordinary user creation 403")
}
