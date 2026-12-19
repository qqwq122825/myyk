package console

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const scope = `($1::text='superadmin' OR u.id=$2::uuid OR ($1='admin' AND u.role='user' AND u.parent_id=$2))`
const userFields = `SELECT jsonb_build_object(
 'id',u.id,'username',u.username,'role',u.role,'apkId',u.apk_id,
 'expiresAt',to_char(u.expires_at,'YYYY-MM-DD"T"HH24:MI:SS.MS"+00:00"'),
 'tgBound',u.tg_bound,'deviceCount',(SELECT count(*) FROM devices d WHERE d.owner_id=u.id AND d.deleted_at IS NULL),
 'serverMode',u.server_mode,'license',u.license_ref,'parentId',u.parent_id,'userQuota',u.user_quota,
 'createdAt',to_char(u.created_at,'YYYY-MM-DD"T"HH24:MI:SS.MS"+00:00"'),'enabled',u.enabled)
 FROM users u WHERE `

func (q *request) user(id string) (object, error) {
	var o object
	err := q.row(userFields+"u.id=$1", id).Scan(&o)
	return o, err
}

func (q *request) csv(name string, rows [][]any) {
	var buf strings.Builder
	buf.WriteRune('\ufeff')
	for _, row := range rows {
		for i, c := range row {
			if i > 0 {
				buf.WriteByte(',')
			}
			v := ""
			if c != nil {
				v = fmt.Sprint(c)
			}
			if b, ok := c.(bool); ok {
				if b {
					v = "True"
				} else {
					v = "False"
				}
			}
			trimmed := strings.TrimSpace(v)
			if (trimmed != "" && strings.ContainsAny(trimmed[:1], "=+-@")) || (v != "" && strings.ContainsAny(v[:1], "\t\r\n")) {
				v = "'" + v
			}
			buf.WriteString(`"` + strings.ReplaceAll(v, `"`, `""`) + `"`)
		}
		buf.WriteString("\r\n")
	}
	q.headers.Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	q.headers.Set("Content-Type", "text/csv; charset=utf-8")
	q.raw = []byte(buf.String())
}

func users(q *request) (any, error) {
	rows, err := q.tx.Query(q.ctx, userFields+scope+" ORDER BY u.apk_id", q.role, q.uid)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[object])
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(q.URL.Path, "/export") {
		return list, nil
	}
	out := [][]any{{"用户名", "角色", "有效期", "TG", "设备", "APK ID", "服务器", "许可证", "所属", "普通用户配额", "创建时间", "状态"}}
	for _, u := range list {
		var parent string
		if u["parentId"] != nil {
			if err = q.row("SELECT username FROM users WHERE id=$1", u["parentId"]).Scan(&parent); err != nil {
				return nil, err
			}
		}
		expiry := u["expiresAt"]
		if expiry == nil {
			expiry = "永久有效"
		}
		out = append(out, []any{u["username"], u["role"], expiry, u["tgBound"], u["deviceCount"], u["apkId"], u["serverMode"], u["license"], parent, u["userQuota"], u["createdAt"], u["enabled"]})
	}
	q.csv("users", out)
	return nil, nil
}

var username = regexp.MustCompile(`^[A-Za-z0-9_.-]{2,32}$`)

func reserved(s string) bool {
	return slices.Contains([]string{"admin", "__proto__", "constructor", "prototype"}, strings.ToLower(s))
}

var forbidden = fail(403, "FORBIDDEN", "无权执行该操作")
var quotaFull = fail(409, "QUOTA_EXCEEDED", "普通用户配额不足")
var hasChildren = fail(409, "HAS_CHILDREN", "仍有下属账号")

type change struct {
	Name    string
	Role    string
	Parent  *string
	Quota   int
	Enabled bool
	Expires *time.Time
}

func (q *request) relation(c change, id string) error {
	if c.Quota < 0 || c.Quota > 100000 || !username.MatchString(c.Name) || !slices.Contains([]string{"superadmin", "admin", "user"}, c.Role) {
		return invalid
	}
	if c.Parent != nil {
		if !validID(*c.Parent) {
			return invalid
		}
		bad := fail(400, "INVALID_PARENT", "所属用户必须是有效的上级管理员")
		if c.Role == "superadmin" || *c.Parent == id {
			return bad
		}
		var role string
		var capacity, used int
		err := q.row(`SELECT role,user_quota,(SELECT count(*) FROM users WHERE parent_id=$1 AND role='user' AND id::text<>$2)
 FROM users WHERE id=$1 AND enabled AND (expires_at IS NULL OR expires_at>now()) FOR UPDATE`, *c.Parent, id).Scan(&role, &capacity, &used)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad
		}
		if err != nil {
			return err
		}
		if role == "user" || c.Role == "admin" && role != "superadmin" {
			return bad
		}
		if role == "admin" && used >= capacity {
			return quotaFull
		}
	}
	if id != "" {
		var n, admins int
		if err := q.row("SELECT count(*),count(*) FILTER(WHERE role='admin') FROM users WHERE parent_id=$1", id).Scan(&n, &admins); err != nil {
			return err
		}
		if n > 0 && (!c.Enabled || c.Role == "user") || admins > 0 && c.Role != "superadmin" {
			return hasChildren
		}
		if c.Role == "admin" && n > c.Quota {
			return quotaFull
		}
	}
	return nil
}

func expiry(days *int) (*time.Time, error) {
	if days == nil {
		return nil, nil
	}
	if *days < 1 || *days > 36500 {
		return nil, invalid
	}
	t := time.Now().UTC().AddDate(0, 0, *days)
	return &t, nil
}

func createUser(q *request) (any, error) {
	days, quota := 365, 5
	var v struct {
		Username, Password, Role string
		ValidityDays, UserQuota  *int
		ParentID                 *string
	}
	v.ValidityDays = &days
	v.UserQuota = &quota
	if q.decode(&v) != nil || !length(v.Password, 8, 128) || reserved(v.Username) || v.UserQuota == nil || *v.UserQuota < 0 || *v.UserQuota > 100000 || v.Role == "superadmin" {
		return nil, invalid
	}
	if q.role == "user" || q.role == "admin" && (v.Role != "user" || v.ParentID == nil || *v.ParentID != q.uid) {
		return nil, forbidden
	}
	c := change{Name: v.Username, Role: v.Role, Parent: v.ParentID, Enabled: true}
	if c.Role == "admin" {
		c.Quota = *v.UserQuota
	}
	exp, err := expiry(v.ValidityDays)
	if err != nil {
		return nil, err
	}
	if err = q.relation(c, ""); err != nil {
		return nil, err
	}
	var id string
	var apk int
	err = q.row(`INSERT INTO users(id,username,password_hash,role,expires_at,parent_id,user_quota)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6) RETURNING id::text,apk_id`, c.Name, hashPassword(v.Password), c.Role, exp, c.Parent, c.Quota).Scan(&id, &apk)
	if err != nil {
		return nil, err
	}
	if err = q.audit("user.create", id, object{"role": c.Role, "apkId": apk, "parentId": c.Parent}); err != nil {
		return nil, err
	}
	q.status = 201
	return q.user(id)
}

func editUser(q *request) (any, error) {
	id := q.PathValue("id")
	if !validID(id) {
		return nil, invalid
	}
	var c change
	err := q.row(`SELECT id::text,username,role,parent_id::text,user_quota,enabled,expires_at FROM users u WHERE u.id=$3 AND
 ($1::text='superadmin' OR ($1='admin' AND role='user' AND parent_id=$2)) FOR UPDATE`, q.role, q.uid, id).Scan(&id, &c.Name, &c.Role, &c.Parent, &c.Quota, &c.Enabled, &c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "用户不存在或无管理权限")
	}
	if err != nil {
		return nil, err
	}
	originalName := c.Name
	var fields map[string]json.RawMessage
	if q.Method == "DELETE" {
		fields = map[string]json.RawMessage{"enabled": json.RawMessage("false")}
	} else if q.decode(&fields) != nil {
		return nil, invalid
	}
	if len(fields) == 0 {
		return nil, fail(400, "NO_CHANGES", "未提供修改字段")
	}
	var days *int
	targets := map[string]any{"username": &c.Name, "role": &c.Role, "parentId": &c.Parent, "userQuota": &c.Quota, "enabled": &c.Enabled, "validityDays": &days}
	for k, b := range fields {
		if targets[k] == nil || json.Unmarshal(b, targets[k]) != nil {
			return nil, invalid
		}
		if string(b) == "null" && k != "validityDays" && k != "parentId" {
			return nil, fail(400, "INVALID_VALUE", "该字段不能为空")
		}
	}
	if fields["validityDays"] != nil {
		c.Expires, err = expiry(days)
		if err != nil {
			return nil, err
		}
	}
	if q.role == "admin" && (c.Role != "user" || c.Parent == nil || *c.Parent != q.uid || c.Quota != 0) {
		return nil, forbidden
	}
	if id == adminID && (c.Name != originalName || c.Role != "superadmin" || c.Parent != nil || !c.Enabled || c.Expires != nil) {
		return nil, fail(403, "PROTECTED_ADMIN", "内置超级管理员不可变更")
	}
	if id != adminID && reserved(c.Name) {
		return nil, fail(400, "INVALID_USERNAME", "用户名为系统保留名称")
	}
	if c.Quota < 0 || c.Quota > 100000 {
		return nil, invalid
	}
	if c.Role != "admin" {
		c.Quota = 0
	}
	if err = q.relation(c, id); err != nil {
		return nil, err
	}
	if err = q.exec("UPDATE users SET username=$1,role=$2,parent_id=$3,user_quota=$4,enabled=$5,expires_at=$6 WHERE id=$7", c.Name, c.Role, c.Parent, c.Quota, c.Enabled, c.Expires, id); err != nil {
		return nil, err
	}
	if !c.Enabled || fields["role"] != nil || fields["parentId"] != nil || fields["validityDays"] != nil {
		if err = q.exec("DELETE FROM sessions WHERE user_id=$1", id); err != nil {
			return nil, err
		}
	}
	if err = q.audit("user.update", id, object{"fields": slices.Sorted(maps.Keys(fields))}); err != nil {
		return nil, err
	}
	if q.Method == "DELETE" {
		q.status = 204
		return nil, q.audit("user.disable", id, nil)
	}
	return q.user(id)
}
