package platform

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestConfig(t *testing.T) {
	name := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(name, []byte(`{"workers":5,"mailbox":4}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YK_WORKERS", "3")
	t.Setenv("YK_API", "127.0.0.1:9101")
	c, err := Load(name)
	if err != nil || c.Workers != 3 || c.Mailbox != 4 {
		t.Fatal(err)
	}
	t.Setenv("YK_API", "0.0.0.0:9000")
	if _, err = Load(name); err == nil {
		t.Fatal("not loopback")
	}
}

func TestHealthVsReady(t *testing.T) {
	mux := http.NewServeMux()
	NewMetrics().Mount(mux, func(context.Context) error { return errors.New("offline") })
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 503, "/metrics": 200} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatal(path, w.Code)
		}
	}
}

func TestSampling(t *testing.T) {
	t.Setenv("YK_LOG_EVERY", "0")
	if _, err := Load(""); err == nil {
		t.Fatal("invalid sampling accepted")
	}
	t.Setenv("YK_LOG_EVERY", "25")
	if c, err := Load(""); err != nil || c.LogEvery != 25 {
		t.Fatal(c.LogEvery, err)
	}
}

func TestTransportConfig(t *testing.T) {
	for _, k := range []string{"YK_ROUTING", "YK_REDIS", "YK_OBJECT_BACKEND", "YK_POSTGRES", "YK_S3_REGION", "YK_S3_BUCKET"} {
		t.Setenv(k, "")
	}
	t.Setenv("YK_ROUTING", "redis")
	if _, err := Load(""); err == nil {
		t.Fatal("missing Redis was accepted")
	}
	t.Setenv("YK_REDIS", "unix:///tmp/test.sock")
	t.Setenv("YK_OBJECT_BACKEND", "s3")
	if _, err := Load(""); err == nil {
		t.Fatal("missing S3 config was accepted")
	}
	t.Setenv("YK_S3_BUCKET", "local-test")
	t.Setenv("YK_S3_REGION", "us-east-1")
	if _, err := Load(""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YK_OBJECT_BACKEND", "unknown")
	if _, err := Load(""); err == nil {
		t.Fatal("unknown backend accepted")
	}
}
