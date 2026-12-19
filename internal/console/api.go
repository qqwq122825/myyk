// Package console implements the existing /api/v1 HTTP contract independently
// of the WS transport. There is no public signup or default password.
package console

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/store"
)

//go:embed migrations/*.sql
var migrations embed.FS

type object = map[string]any
type api struct {
	*store.Stores
	origins      []string
	secure       bool
	dummy        string
	cookiePrefix string
	demo         bool
}
type request struct {
	*api
	*http.Request
	tx                           pgx.Tx
	ctx                          context.Context
	uid, role, sid, csrf, device string
	status                       int
	headers                      http.Header
	raw                          []byte
	cursor                       *string
	paged                        bool
	commit, rollback             []func()
}
type handler func(*request) (any, error)
type fault struct {
	status        int
	code, message string
}

func (f *fault) Error() string        { return f.code }
func fail(n int, k, msg string) error { return &fault{n, k, msg} }

var invalid = fail(422, "VALIDATION_ERROR", "请求字段、类型或长度不符合接口约束")
var missingDB = fail(503, "DATABASE_UNAVAILABLE", "数据库暂不可用")
var noCache = fail(503, "REDIS_UNAVAILABLE", "在线状态服务不可用")

func length(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max && !strings.ContainsRune(s, 0)
}

func validID(s string) bool { return len(s) == 36 && uuid.Validate(s) == nil }
func (q *request) decode(dst any) error {
	b, err := io.ReadAll(io.LimitReader(q.Body, 262145))
	if err != nil || len(b) > 262144 || !utf8.Valid(b) || !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		return invalid
	}
	if strings.HasPrefix(q.URL.Path, "/api/v1/client/") || q.URL.Path == "/api/v1/enrollments" {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil || tok == nil {
				return invalid
			}
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

type Console struct{}

func (Console) Ready(ctx context.Context, s *store.Stores) error {
	if s.DB == nil || s.Cache == nil {
		return errors.New("console requires PostgreSQL and Redis")
	}
	var ok bool
	if err := s.DB.QueryRow(ctx, "SELECT to_regclass('users') IS NOT NULL AND to_regclass('sessions') IS NOT NULL AND to_regclass('support_sessions') IS NOT NULL").Scan(&ok); err != nil || !ok {
		return errors.New("migrations required")
	}
	return nil
}
func (Console) Setup(action string, mux *http.ServeMux, s *store.Stores) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	switch action {
	case "panel-install":
		return mountInstaller(mux, s, strings.Split(os.Getenv("YK_ORIGINS"), ","))
	case "migrate":
		dir, err := fs.Sub(migrations, "migrations")
		if err != nil {
			return err
		}
		if platform.MigrateAll(ctx, s, dir, module.Registered()...) != nil {
			return errors.New("migration failed: check YK_POSTGRES, schema and grants")
		}
		fmt.Println("migrations ready")
		return nil
	case "seed-demo":
		return prepareDemo(ctx, s)
	case "init-admin":
		if s.DB == nil {
			return errors.New("YK_POSTGRES required")
		}
		name := os.Getenv("YK_INIT_USERNAME")
		if name == "" {
			name = "admin"
		}
		if err := initNamedAdmin(ctx, s, name, os.Stdin); err != nil {
			return err
		}
		fmt.Println("admin created")
		return nil
	case "":
	default:
		return errors.New("expected migrate or init-admin")
	}
	origins := os.Getenv("YK_ORIGINS")
	if origins == "" {
		origins = "http://127.0.0.1:5173,http://localhost:5173"
	}
	a := &api{Stores: s, origins: strings.Split(origins, ","), secure: os.Getenv("YK_SECURE_COOKIES") == "true",
		cookiePrefix: os.Getenv("YK_COOKIE_PREFIX")}
	if root := os.Getenv("YK_DEMO_UI"); root != "" {
		if s.Schema != demoSchema {
			return errors.New("demo UI requires ykgo_demo")
		}
		a.demo = true
		if a.cookiePrefix == "" {
			a.cookiePrefix = "ykdemo_"
		}
		if err := mountDemo(mux, root); err != nil {
			return err
		}
	}
	if !a.demo {
		if err := mountInstaller(mux, s, a.origins); err != nil {
			return err
		}
	}
	if s.DB != nil {
		a.dummy = hashPassword(secret())
	}
	sub := http.NewServeMux()
	a.routes(sub)
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		w.Header().Add("Vary", "Origin")
		allowed := origin != "" && len(r.Header.Values("Origin")) == 1 && slices.Contains(a.origins, origin)
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == "OPTIONS" {
			if !allowed {
				http.Error(w, "origin not allowed", 403)
				return
			}
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-CSRF-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PATCH,DELETE,OPTIONS")
			w.WriteHeader(200)
			return
		}
		sub.ServeHTTP(w, r)
	})
	return nil
}

func (a *api) routes(mux *http.ServeMux) {
	for pattern, h := range map[string]handler{
		"POST /auth/login":                          login,
		"GET /auth/session":                         session,
		"POST /auth/logout":                         logout,
		"GET /users":                                users,
		"GET /users/export":                         users,
		"POST /users":                               createUser,
		"PATCH /users/{id}":                         editUser,
		"DELETE /users/{id}":                        editUser,
		"GET /devices":                              devices,
		"GET /devices/export":                       devices,
		"GET /devices/{id}":                         deviceDetail,
		"PATCH /devices/{id}":                       editDevice,
		"POST /devices/assign":                      batch,
		"POST /devices/groups":                      batch,
		"POST /devices/clear-offline":               clearOffline,
		"POST /enrollments":                         enrollment,
		"DELETE /enrollments/{id}":                  cancelEnrollment,
		"POST /client/register":                     register,
		"POST /client/online":                       online,
		"POST /client/state":                        state,
		"GET /client/config":                        config,
		"POST /client/event":                        events,
		"POST /devices/{id}/command":                deviceCommand,
		"GET /devices/{id}/screen":                  deviceFrame,
		"POST /devices/{id}/revoke":                 revoke,
		"POST /devices/{id}/support":                support,
		"DELETE /devices/{id}/support":              support,
		"POST /devices/{id}/support/{sid}/viewer":   viewer,
		"DELETE /devices/{id}/support/{sid}/viewer": viewer,
		"POST /client/support/consent":              consent,
		"POST /client/frame":                        upload,
		"GET /devices/{id}/frame":                   snapshot,
	} {
		if a.demo && !demoAllowed(pattern) {
			continue
		}
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api/v1"+path, func(w http.ResponseWriter, r *http.Request) { a.serve(w, r, h) })
	}
}

func (a *api) serve(w http.ResponseWriter, r *http.Request, h handler) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	q := &request{api: a, Request: r, ctx: ctx, headers: http.Header{}, status: 200}
	data, err := q.transact(h)
	var result object
	if err != nil {
		var e *fault
		var pg *pgconn.PgError
		if !errors.As(err, &e) {
			e = &fault{503, "DATABASE_UNAVAILABLE", "数据库暂不可用"}
			if errors.As(err, &pg) {
				if pg.Code == "23505" {
					e = &fault{409, "DUPLICATE", "用户名或 APK ID 已被使用"}
				} else if strings.HasPrefix(pg.Code, "23") {
					e = &fault{409, "CONSTRAINT_ERROR", "数据不符合数据库约束，未保存任何更改"}
				}
				slog.Warn("database error", "code", pg.Code, "request_id", w.Header().Get("X-Request-ID"))
			}
		}
		q.status = e.status
		result = object{"ok": false, "error": object{"code": e.code, "message": e.message}}
		if q.status == 429 && q.headers.Get("Retry-After") != "" {
			w.Header().Set("Retry-After", q.headers.Get("Retry-After"))
		}
	} else {
		for name, v := range q.headers {
			w.Header()[name] = v
		}
		if q.raw != nil {
			w.WriteHeader(q.status)
			_, _ = w.Write(q.raw)
			return
		}
		result = object{"ok": true, "data": data}
		if q.paged {
			result["nextCursor"] = q.cursor
		}
	}
	if q.status == 204 || q.status == 304 {
		w.WriteHeader(q.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(q.status)
	_ = json.NewEncoder(w).Encode(result)
}

func (q *request) transact(h handler) (any, error) {
	path := q.URL.Path
	client := strings.HasPrefix(path, "/api/v1/client/")
	if !client {
		for _, key := range []string{"console_session", "console_csrf"} {
			count := 0
			for _, line := range q.Header.Values("Cookie") {
				for _, item := range strings.Split(line, ";") {
					k, _, _ := strings.Cut(item, "=")
					if strings.TrimSpace(k) == q.cookiePrefix+key {
						count++
					}
				}
			}
			if count > 1 {
				if key == "console_session" {
					return nil, fail(401, "UNAUTHENTICATED", "请重新登录")
				}
				return nil, fail(403, "CSRF_INVALID", "请刷新登录状态后重试")
			}
		}
		if q.write() && (len(q.Header.Values("Origin")) != 1 || q.Header.Get("Origin") == "" || !slices.Contains(q.origins, q.Header.Get("Origin"))) {
			return nil, fail(403, "ORIGIN_FORBIDDEN", "请求来源不受信任")
		}
	}
	if q.DB == nil {
		return nil, missingDB
	}
	tx, err := q.DB.Begin(q.ctx)
	if err != nil {
		return nil, err
	}
	q.tx = tx
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
			for _, fn := range q.rollback {
				fn()
			}
		}
	}()
	lock := "pg_advisory_xact_lock_shared"
	if q.write() && strings.HasPrefix(path, "/api/v1/users") {
		lock = "pg_advisory_xact_lock"
	}
	if err = q.exec("SELECT " + lock + "(hashtextextended(current_schema() || '.authorization',0))"); err != nil {
		return nil, err
	}
	if client {
		if path != "/api/v1/client/register" {
			err = q.authenticateDevice()
		}
	} else if path != "/api/v1/auth/login" {
		err = q.authenticate()
	}
	if err != nil {
		return nil, err
	}
	data, err := h(q)
	if err != nil && !errors.Is(err, invalidLogin) {
		return nil, err
	}
	if e := tx.Commit(q.ctx); e != nil {
		return nil, e
	}
	committed = true
	for _, fn := range q.commit {
		fn()
	}
	return data, err
}

func (q *request) write() bool { return q.Method != "GET" && q.Method != "HEAD" }
func (q *request) exec(query string, args ...any) error {
	_, err := q.tx.Exec(q.ctx, query, args...)
	return err
}

func (q *request) row(query string, args ...any) pgx.Row { return q.tx.QueryRow(q.ctx, query, args...) }
func (q *request) audit(action, target string, detail object) error {
	if detail == nil {
		detail = object{}
	}
	return q.exec("INSERT INTO audit(actor_id,action,target,detail) VALUES(nullif($1,'')::uuid,$2,$3,$4)", q.uid, action, target, detail)
}
