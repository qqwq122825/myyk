// Package panelui embeds the built production UI in the single panel executable.
package panelui

import (
	"embed"
	"errors"
	"net/http"
	"strconv"
)

//go:embed static
var assets embed.FS

var routes = map[string]string{"/": "index.html", "/device": "index.html", "/ykgo/app.js": "app.js", "/ykgo/app.css": "app.css", "/ykgo/favicon.svg": "favicon.svg"}

func Ready() error {
	for _, name := range []string{"index.html", "app.js", "app.css", "favicon.svg"} {
		if b, err := assets.ReadFile("static/" + name); err != nil || len(b) == 0 {
			return errors.New("UI not packed; run make panel-build before adding bin/ykgo to the panel")
		}
	}
	return nil
}

func Mount(mux *http.ServeMux, pending bool) {
	for path := range routes {
		pattern := path
		if path == "/" {
			pattern = "/{$}"
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" && r.Method != "HEAD" {
				w.Header().Set("Allow", "GET, HEAD")
				w.WriteHeader(405)
				return
			}
			if pending && r.URL.Path == "/" {
				http.Redirect(w, r, "/install", http.StatusTemporaryRedirect)
				return
			}
			name, ok := routes[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			b, err := assets.ReadFile("static/" + name)
			if err != nil {
				http.Error(w, "UI build missing", 503)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
			w.Header().Set("Content-Type", map[string]string{"index.html": "text/html; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "app.css": "text/css; charset=utf-8", "favicon.svg": "image/svg+xml"}[name])
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			if r.Method != "HEAD" {
				_, _ = w.Write(b)
			}
		})
	}
}
