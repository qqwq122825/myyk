package app

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestLocalTLSProxy(t *testing.T) {
	target := os.Getenv("YK_TEST_PROXY")
	if target == "" {
		t.Skip("requires the local verification stack")
	}
	host, _, err := net.SplitHostPort(target)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("expected loopback fixture")
	}
	upstream := &url.URL{Scheme: "http", Host: target}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	mux := http.NewServeMux()
	mux.Handle("GET /echo", proxy)
	mux.Handle("GET /readyz", proxy)
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	for path, want := range map[string]string{"/echo?q=hello": "hello", "/readyz": "ready", "/metrics": "404 page not found"} {
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.TLS == nil || strings.TrimSpace(string(b)) != want {
			t.Fatal(path, err, string(b))
		}
		t.Log(path, resp.StatusCode)
	}
}
