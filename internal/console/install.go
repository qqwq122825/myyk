package console

import (
	"context"
	_ "embed"
	"errors"
	"html/template"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"ykgo.local/core/internal/store"
)

//go:embed install.html
var installerHTML string

var installerPage = template.Must(template.New("install").Parse(installerHTML))

type installer struct {
	db                *store.Stores
	dir, origin, host string
}

func mountInstaller(mux *http.ServeMux, db *store.Stores, origins []string) error {
	dir, origin := os.Getenv("YK_INSTALL_DIR"), os.Getenv("YK_INSTALL_ORIGIN")
	if dir == "" && origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != u.Scheme+"://"+u.Host ||
		!slices.Contains(origins, origin) || (u.Scheme != "https" &&
		!(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) ||
		!filepath.IsAbs(dir) || filepath.Clean(dir) == "/" || db.DB == nil || db.Cache == nil {
		return errors.New("invalid web installer configuration")
	}
	h := &installer{db: db, dir: dir, origin: origin, host: u.Host}
	mux.Handle("/install", h)
	mux.Handle("/install/{$}", h)
	return nil
}

func (h *installer) render(w http.ResponseWriter, code int, state, message string) {
	w.WriteHeader(code)
	_ = installerPage.Execute(w, struct{ State, Message, Origin string }{state, message, h.origin})
}

func (h *installer) installed(ctx context.Context) (bool, error) {
	// A pre-existing CLI configuration is pending, not proof of installation.
	lock := filepath.Join(h.dir, "install.lock")
	info, err := os.Lstat(lock)
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() > 4096 || info.Mode().Perm()&0077 != 0 {
			return true, nil
		}
		b, e := os.ReadFile(lock)
		if e != nil || !strings.HasPrefix(string(b), "state=pending\n") {
			return true, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	// The database is authoritative even after loss of the local lock file.
	var exists bool
	err = h.db.DB.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users)").Scan(&exists)
	return exists, err
}

func (h *installer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != h.host {
		http.NotFound(w, r)
		return
	}
	post := r.Method == "POST"
	if !post && r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD, POST")
		w.WriteHeader(405)
		return
	}
	unavailable := func() {
		h.render(w, 503, "offline", "请管理员检查服务状态、数据库连接和安装目录权限，然后刷新本页。")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	done, err := h.installed(ctx)
	if err != nil {
		unavailable()
		return
	}
	if done {
		code := 200
		if post {
			code = 409
		}
		h.render(w, code, "locked", "")
		return
	}

	keyFile := filepath.Join(h.dir, "install.key")
	dir, err := os.Lstat(h.dir)
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		unavailable()
		return
	}
	info, err := os.Lstat(keyFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128 {
		unavailable()
		return
	}
	token, err := os.ReadFile(keyFile)
	key := strings.TrimSpace(string(token))
	if err != nil || len(key) != 48 || h.db.Ping(ctx) != nil || (Console{}).Ready(ctx, h.db) != nil {
		unavailable()
		return
	}
	if !post {
		h.render(w, 200, "form", "")
		return
	}
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.origin {
		h.render(w, 403, "offline", "来源不匹配，请从本站安装地址重新打开。")
		return
	}
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err != nil || kind != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" ||
		r.ParseForm() != nil {
		h.render(w, 400, "form", "请通过本页表单提交安装信息。")
		return
	}
	form := r.PostForm
	if !same(key, strings.TrimSpace(form.Get("key"))) {
		h.render(w, 403, "form", "安装码不正确，请核对服务器上的一次性安装码。")
		return
	}
	name, pass := strings.TrimSpace(form.Get("username")), form.Get("password")
	switch {
	case !username.MatchString(name) || (name != "admin" && reserved(name)):
		h.render(w, 422, "form", "用户名无效或已保留，请使用 2–32 位字母、数字、点、下划线或短线。")
		return
	case !utf8.ValidString(pass) || !length(pass, 8, 128) || strings.ContainsAny(pass, "\r\n"):
		h.render(w, 422, "form", "密码须为 8–128 个字符，不能包含换行。")
		return
	case pass != form.Get("confirm"):
		h.render(w, 422, "form", "两次输入的密码不一致，请重新填写。")
		return
	}

	// Prepare a private file before committing. Only the winning database
	// transaction can publish it. Never write the install key or password.
	tmp, err := os.CreateTemp(h.dir, ".install-*")
	if err != nil {
		unavailable()
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString("state=ready\nusername=" + name + "\ncompleted_at=" + time.Now().UTC().Format(time.RFC3339) + "\nsteps=migrate,admin,web\n")
	if err == nil {
		err = tmp.Sync()
	}
	if tmp.Close() != nil || err != nil {
		unavailable()
		return
	}
	if err = initNamedAdmin(ctx, h.db, name, strings.NewReader(pass)); err != nil {
		if done, e := h.installed(ctx); e == nil && done {
			h.render(w, 409, "locked", "")
		} else {
			unavailable()
		}
		return
	}
	lockErr := os.Rename(tmp.Name(), filepath.Join(h.dir, "install.lock"))
	keyErr := os.Remove(keyFile)
	if lockErr != nil || keyErr != nil {
		h.render(w, 500, "locked", "管理员账号已创建。请管理员核对安装锁与安装码文件的清理状态，不要再次安装。")
		return
	}
	h.render(w, 201, "success", "")
}
