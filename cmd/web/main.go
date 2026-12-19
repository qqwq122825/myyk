// Command web is the unprivileged, panel-managed site. Nginx routes requests to
// the API separately. This service never needs a database or a session secret.
package main

import (
	"log"
	"net/http"
	"os"
	"time"
)

func site(dir string) http.Handler {
	assets := map[string]string{"/": "index.html", "/device": "index.html", "/ykgo/app.css": "app.css", "/ykgo/app.js": "app.js", "/ykgo/favicon.svg": "favicon.svg"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
		file, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", 405)
			return
		}
		// Reopen the release symlink for every request, including after a rollback.
		root, err := os.OpenRoot(dir)
		if err != nil {
			http.Error(w, "site unavailable", 503)
			return
		}
		defer root.Close()
		b, err := root.ReadFile(file)
		if err != nil {
			http.Error(w, "asset unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", map[string]string{"index.html": "text/html; charset=utf-8", "app.css": "text/css; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "favicon.svg": "image/svg+xml"}[file])
		w.Write(b)
	})
}

func main() {
	dir := os.Getenv("YK_SITE_DIR")
	if dir == "" {
		dir = "/opt/ykgo/bin/site"
	}
	srv := &http.Server{Addr: "127.0.0.1:9110", Handler: site(dir), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32768}
	log.Printf("YKGO web listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
