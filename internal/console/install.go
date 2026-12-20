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
	"sync"
	"time"
	"unicode/utf8"

	"ykgo.local/core/internal/store"
)

//go:embed install.html
var installerHTML string

var installerPage = template.Must(template.New("install").Parse(installerHTML))

type installer struct {
	db                     *store.Stores
	file                   string
	configuring            sync.Mutex
	dir, origin, host      string
	local, restrictedProxy bool
	bootstrapToken         bool
	standalone             bool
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
		!filepath.IsAbs(dir) || filepath.Clean(dir) == "/" || (db.DB == nil && os.Getenv("YK_PG_FILE") == "") || db.Cache == nil {
		return errors.New("invalid web installer configuration")
	}
	h := &installer{db: db, file: os.Getenv("YK_PG_FILE"), dir: dir, origin: origin, host: u.Host,
		local:           u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback(),
		restrictedProxy: os.Getenv("YK_INSTALL_ACCESS") == "restricted-proxy",
		bootstrapToken:  os.Getenv("YK_INSTALL_ACCESS") == "bootstrap-token" || os.Getenv("YK_INSTALL_ACCESS") == "standalone",
		standalone:      os.Getenv("YK_INSTALL_ACCESS") == "standalone",
	}
	if h.bootstrapToken {
		done, stateErr := h.installed(context.Background())
		if stateErr != nil {
			return stateErr
		}
		if !done {
			if err := ensureInstallToken(dir); err != nil {
				return err
			}
		}
	}
	mux.Handle("/install", h)
	mux.Handle("/install/{$}", h)
	return nil
}

type installView struct {
	State, Message, Origin                         string
	Host, Port, User, Nonce                        string
	Pending                                        bool
	Step                                           int
	Database, Schema                               string
	Major                                          int
	Socket, RedisOK, PostgresOK, FilesOK, TablesOK bool
}

func (v installView) render(w http.ResponseWriter, code int, state, message string) {
	v.State, v.Message = state, message
	if state == "panel" {
		v.Nonce = secret()
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; connect-src 'self'; script-src 'nonce-"+v.Nonce+"'")
	}
	w.WriteHeader(code)
	_ = installerPage.Execute(w, v)
}

// Check the runtime connection only after the panel has configured one.
func (h *installer) check(ctx context.Context, v *installView) {
	if dir, err := os.Lstat(h.dir); err == nil && dir.IsDir() && dir.Mode().Perm()&0077 == 0 {
		if f, err := os.CreateTemp(h.dir, ".check-*"); err == nil {
			closeErr := f.Close()
			v.FilesOK = os.Remove(f.Name()) == nil && closeErr == nil
		}
	}
	v.RedisOK = h.db.Cache.Ping(ctx).Err() == nil
	v.Schema = h.db.Schema
	if h.db.DB == nil {
		v.Pending = true
		return
	}
	v.PostgresOK = h.db.DB.QueryRow(ctx, `SELECT current_database(), current_setting('server_version_num')::int / 10000, inet_server_addr() IS NULL`).Scan(&v.Database, &v.Major, &v.Socket) == nil
	if v.PostgresOK && (Console{}).Ready(ctx, h.db) == nil {
		var permitted bool
		err := h.db.DB.QueryRow(ctx, `SELECT has_schema_privilege(current_user,$1::text,'USAGE')
            AND has_table_privilege(current_user,'users','SELECT')
            AND has_table_privilege(current_user,'users','INSERT')`, v.Schema).Scan(&permitted)
		v.TablesOK = err == nil && permitted
	}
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
	if h.db.DB == nil {
		return false, nil
	}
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
	// The proxy marker is explicit and overwritten by this site's exact location.
	// Old IP-restricted sites stay private; new sites authenticate bootstrap access.
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() ||
		(!h.local && !h.standalone && !((h.restrictedProxy && r.Header.Get("X-YK-Install-Access") == "restricted") ||
			(h.bootstrapToken && r.Header.Get("X-YK-Install-Access") == "bootstrap-token"))) {
		http.NotFound(w, r)
		return
	}
	v := installView{Origin: h.origin, Step: 1}
	unavailable := func() {
		v.render(w, 503, "offline", "请检查服务器上的数据库连接和安装目录权限，再重新检测。")
	}
	if post && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.origin) {
		v.render(w, 403, "offline", "来源不匹配，请从本站安装地址重新打开。")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	done, stateErr := h.installed(ctx)
	if done {
		code := 200
		if post {
			code = 409
		}
		v.render(w, code, "locked", "")
		return
	}
	if stateErr != nil && h.db.DB == nil {
		unavailable()
		return
	}
	// Completed installations expose only the locked status above, never a setup
	// form. On a new database, authenticate before any environment/DB details.
	if h.bootstrapToken && !h.authorizeBootstrap(w, r, v) {
		return
	}
	h.check(ctx, &v)
	if !v.FilesOK || !v.RedisOK || (!v.Pending && !v.PostgresOK) {
		v.render(w, 503, "environment", "请先处理未通过的项目，再重新检测。")
		return
	}
	if !post && r.URL.Query().Get("step") != "database" && r.URL.Query().Get("step") != "admin" {
		v.render(w, 200, "environment", "")
		return
	}
	if post {
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err != nil || kind != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" ||
			r.ParseForm() != nil {
			v.render(w, 400, "offline", "请通过本页表单提交安装信息。")
			return
		}
		if !v.Pending && r.PostForm.Get("action") != "" {
			v.render(w, 409, "offline", "数据库连接已配置，不能通过安装页替换。")
			return
		}
	}
	if v.Pending {
		h.panelDatabase(ctx, w, r, v)
		return
	}
	v.Step = 2
	if stateErr != nil || !v.TablesOK {
		v.render(w, 503, "database", "请先检查数据库迁移和应用账号读写权限，再重新检测。")
		return
	}
	if !post && r.URL.Query().Get("step") == "database" {
		v.render(w, 200, "database", "")
		return
	}
	v.Step = 3
	if !post {
		v.render(w, 200, "form", "")
		return
	}
	form := r.PostForm
	name, pass := strings.TrimSpace(form.Get("username")), form.Get("password")
	switch {
	case !username.MatchString(name) || (name != "admin" && reserved(name)):
		v.render(w, 422, "form", "用户名无效或已保留，请使用 2–32 位字母、数字、点、下划线或短线。")
		return
	case !utf8.ValidString(pass) || !length(pass, 8, 128) || strings.ContainsAny(pass, "\r\n"):
		v.render(w, 422, "form", "密码须为 8–128 个字符，不能包含换行。")
		return
	case pass != form.Get("confirm"):
		v.render(w, 422, "form", "两次输入的密码不一致，请重新填写。")
		return
	}

	// Prepare a private file before committing. Only the winning database
	// transaction can publish it. Never write the password.
	tmp, err := os.CreateTemp(h.dir, ".install-*")
	if err != nil {
		unavailable()
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString("state=ready\nusername=" + name + "\ncompleted_at=" + time.Now().UTC().Format(time.RFC3339) + "\nsteps=environment,database,admin\n")
	if err == nil {
		err = tmp.Sync()
	}
	if tmp.Close() != nil || err != nil {
		unavailable()
		return
	}
	if err = initNamedAdmin(ctx, h.db, name, strings.NewReader(pass)); err != nil {
		if done, e := h.installed(ctx); e == nil && done {
			v.render(w, 409, "locked", "")
		} else {
			unavailable()
		}
		return
	}
	if err = os.Rename(tmp.Name(), filepath.Join(h.dir, "install.lock")); err != nil {
		v.render(w, 500, "locked", "管理员账号已创建。请管理员核对安装锁的写入权限，不要再次安装。")
		return
	}
	v.render(w, 201, "success", "")
}
