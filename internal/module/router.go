package module

import (
	"net/http"
	"slices"
	"strings"
)

type Router interface {
	HandleFunc(pattern string, h http.HandlerFunc)
	Use(func(http.Handler) http.Handler)
	Group(prefix string) Router
}

type router struct {
	mux        *http.ServeMux
	prefix     string
	middleware []func(http.Handler) http.Handler
}

func NewRouter(mux *http.ServeMux) Router { return &router{mux: mux} }

func (r *router) Use(mw func(http.Handler) http.Handler) {
	r.middleware = append(r.middleware, mw)
}

// Group snapshots the parent's middleware; siblings cannot mutate one another.
func (r *router) Group(prefix string) Router {
	if !strings.HasPrefix(prefix, "/") || strings.ContainsAny(prefix, " \t?#") {
		panic("invalid route prefix")
	}
	return &router{r.mux, r.prefix + strings.TrimSuffix(prefix, "/"), slices.Clone(r.middleware)}
}

func (r *router) HandleFunc(pattern string, f http.HandlerFunc) {
	if r.prefix != "" {
		i := strings.IndexByte(pattern, '/')
		if i < 0 {
			panic("missing route path")
		}
		pattern = pattern[:i] + r.prefix + pattern[i:]
	}
	var h http.Handler = f
	for _, mw := range slices.Backward(r.middleware) {
		h = mw(h)
	}
	r.mux.Handle(pattern, h)
}
