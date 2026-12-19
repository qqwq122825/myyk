package console

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/panelpg"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/store"
)

// A test does not initialize the schema or save the submitted credentials.
func (h *installer) panelDatabase(ctx context.Context, w http.ResponseWriter, r *http.Request, v installView) {
	v.Step = 2
	v.Host, v.Port = "127.0.0.1", "5432"
	if r.Method != "POST" {
		v.render(w, 200, "panel", "")
		return
	}
	form := r.PostForm
	op := form.Get("action")
	reply := func(code int, msg string) {
		if op == "test" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(code)
			_, _ = w.Write([]byte(msg))
			return
		}
		v.render(w, code, "panel", msg)
	}
	if op != "initialize" && op != "test" {
		reply(409, "请先配置数据库。")
		return
	}
	if !h.configuring.TryLock() {
		reply(409, "正在处理数据库配置，请稍后再试。")
		return
	}
	defer h.configuring.Unlock()
	if _, err := os.Lstat(h.file); !errors.Is(err, os.ErrNotExist) {
		reply(409, "数据库连接已保存，刷新后继续安装。")
		return
	}
	v.Host = strings.ToLower(strings.TrimSpace(form.Get("host")))
	if v.Host == "localhost" {
		v.Host = "127.0.0.1"
	}
	v.Port = strings.TrimSpace(form.Get("port"))
	v.Database = strings.TrimSpace(form.Get("database"))
	v.User = strings.TrimSpace(form.Get("user"))
	db := panelpg.Database{Host: v.Host, Port: v.Port, Database: v.Database, User: v.User, Password: form.Get("dbpassword")}
	if err := db.Validate(); err != nil {
		reply(422, "请检查服务器允许的地址和端口、专用库名、用户名及密码。")
		return
	}
	s, err := store.Open(ctx, db.DSN(), "", h.db.Schema)
	if err != nil {
		reply(422, "数据库配置无效。")
		return
	}
	defer s.Close()
	var major int
	var dedicated, canCreate, empty bool
	err = s.DB.QueryRow(ctx, `SELECT current_setting('server_version_num')::int / 10000,
        NOT rolsuper AND NOT rolcreaterole AND NOT rolcreatedb AND NOT rolreplication,
        has_database_privilege(current_user,current_database(),'CREATE') AND NOT pg_is_in_recovery(),
        NOT EXISTS(SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
          WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
          AND c.relkind IN ('r','p','v','m','S','f'))
        AND NOT EXISTS(SELECT FROM pg_namespace WHERE nspname=$1)
        FROM pg_roles WHERE rolname=current_user`, s.Schema).Scan(&major, &dedicated, &canCreate, &empty)
	switch {
	case err != nil:
		reply(422, "连接失败，请检查数据库地址、端口、账号、密码和访问权限。")
		return
	case major < 16:
		reply(422, "请使用 PostgreSQL 16 或更新版本。")
		return
	case !dedicated:
		reply(422, "请使用宝塔分配给该库的普通账号，不要使用数据库管理员。")
		return
	case !canCreate:
		reply(422, "该账号需要在目标数据库中创建数据模式的权限。")
		return
	case !empty:
		reply(409, "目标库已有数据或已初始化。请选择新建的空库，不会覆盖原数据。")
		return
	}
	if op == "test" {
		reply(200, "连接成功，空库和建表权限检查通过。")
		return
	}
	tmp, err := db.Stage(h.file)
	if err != nil {
		reply(503, "无法保存配置，请检查私有目录权限。")
		return
	}
	defer os.Remove(tmp)
	files, err := fs.Sub(migrations, "migrations")
	if err != nil || platform.MigrateAll(ctx, s, files, module.Registered()...) != nil {
		reply(503, "初始化未完成，请核对数据库权限和迁移状态。")
		return
	}
	if err = os.Link(tmp, h.file); err != nil {
		reply(503, "数据表已创建，但无法发布配置。请管理员核对目录状态，勿重复安装。")
		return
	}
	v.Major = major
	v.render(w, 200, "connected", "")
}
