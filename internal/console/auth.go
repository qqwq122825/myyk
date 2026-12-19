package console

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	"ykgo.local/core/internal/store"
)

const adminID = "00000000-0000-0000-0000-000000000001"
const profile = "$argon2id$v=19$m=65536,t=3,p=4$"

var invalidLogin = fail(401, "INVALID_CREDENTIALS", "账号或密码不正确，或账号不可用")
var hashing = make(chan struct{}, 2)

func derive(p string, salt []byte) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(p), salt, 3, 65536, 4, 32)
}

func hashPassword(p string) string {
	var salt [16]byte
	rand.Read(salt[:])
	b := base64.RawStdEncoding
	return profile + b.EncodeToString(salt[:]) + "$" + b.EncodeToString(derive(p, salt[:]))
}

func verify(p, encoded string) bool {
	tail, ok := strings.CutPrefix(encoded, profile)
	if !ok {
		return false
	}
	a, b, ok := strings.Cut(tail, "$")
	if !ok {
		return false
	}
	salt, e := base64.RawStdEncoding.DecodeString(a)
	expected, f := base64.RawStdEncoding.DecodeString(b)
	if e != nil || f != nil || len(salt) != 16 || len(expected) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(derive(p, salt), expected) == 1
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func digest(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func same(a, b string) bool  { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func initAdmin(ctx context.Context, s *store.Stores, in io.Reader) error {
	return initNamedAdmin(ctx, s, "admin", in)
}

func initNamedAdmin(ctx context.Context, s *store.Stores, name string, in io.Reader) error {
	if !username.MatchString(name) || (name != "admin" && reserved(name)) {
		return errors.New("invalid or reserved administrator name")
	}
	b, err := io.ReadAll(io.LimitReader(in, 1024))
	p := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if err != nil || !length(p, 8, 128) || strings.ContainsAny(p, "\r\n") {
		return errors.New("provide one 8–128 character password via stdin")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return missingDB
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO users(id,username,password_hash,role,apk_id)
        SELECT $1,$2,$3,'superadmin',1 WHERE NOT EXISTS (SELECT 1 FROM users)`,
		adminID, name, hashPassword(p))
	if err != nil || tag.RowsAffected() != 1 {
		return errors.New("admin not created; check migrations or existing account")
	}
	return tx.Commit(ctx)
}

func (q *request) cookie(name string) string {
	c, err := q.Cookie(q.cookiePrefix + name)
	if err != nil {
		return ""
	}
	return c.Value
}

func (q *request) set(name, value string) {
	age := 43200
	if value == "" {
		age = -1
	}
	q.headers.Add("Set-Cookie", (&http.Cookie{Name: q.cookiePrefix + name, Value: value, MaxAge: age, Secure: q.secure, HttpOnly: name == "console_session", Path: "/", SameSite: http.SameSiteLaxMode}).String())
}

func (q *request) authenticate() error {
	s := q.cookie("console_session")
	if !length(s, 32, 256) {
		return fail(401, "UNAUTHENTICATED", "请先登录")
	}
	key := digest(s)
	if err := q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", q.Schema+".session."+key); err != nil {
		return err
	}
	err := q.row(`SELECT u.id::text,u.role,s.id::text,s.csrf_hash FROM sessions s JOIN users u ON u.id=s.user_id
 WHERE s.token_hash=$1 AND s.expires_at>clock_timestamp() AND u.enabled AND (u.expires_at IS NULL OR u.expires_at>clock_timestamp()) FOR SHARE OF s,u`, key).Scan(&q.uid, &q.role, &q.sid, &q.csrf)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(401, "UNAUTHENTICATED", "会话无效、已过期或账号已停用")
	}
	if err != nil {
		return err
	}
	if q.write() {
		c := q.cookie("console_csrf")
		h := q.Header.Values("X-CSRF-Token")
		if len(h) != 1 || !length(c, 32, 256) || !same(c, h[0]) || !same(digest(c), q.csrf) {
			return fail(403, "CSRF_INVALID", "CSRF 校验失败，请刷新登录状态后重试")
		}
	}
	return nil
}

func login(q *request) (any, error) {
	var in struct{ Username, Password string }
	if q.decode(&in) != nil || !length(in.Username, 2, 32) || !length(in.Password, 1, 128) {
		return nil, invalid
	}
	name := strings.ToLower(strings.TrimSpace(in.Username))
	ip, _, _ := net.SplitHostPort(q.RemoteAddr)
	key := digest(name + "\x00" + ip)
	if err := q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", q.Schema+".login."+key); err != nil {
		return nil, err
	}
	var limited bool
	if err := q.row("SELECT EXISTS(SELECT 1 FROM login_attempts WHERE key_hash=$1 AND failures>=10 AND last_at>now()-interval '15 minutes')", key).Scan(&limited); err != nil {
		return nil, err
	}
	if limited {
		return nil, fail(429, "LOGIN_RATE_LIMITED", "登录尝试过多，请稍后再试")
	}
	var id, hash string
	var active bool
	err := q.row("SELECT id::text,password_hash,enabled AND (expires_at IS NULL OR expires_at>clock_timestamp()) FROM users WHERE lower(username)=$1 FOR SHARE", name).Scan(&id, &hash, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = q.dummy
	} else if err != nil {
		return nil, err
	}
	if !verify(in.Password, hash) || !active {
		if err = q.exec(`INSERT INTO login_attempts(key_hash) VALUES($1) ON CONFLICT(key_hash) DO UPDATE SET failures=CASE WHEN login_attempts.last_at<now()-interval '15 minutes' THEN 1 ELSE login_attempts.failures+1 END,last_at=now()`, key); err != nil {
			return nil, err
		}
		if err = q.audit("auth.login.failed", "account", nil); err != nil {
			return nil, err
		}
		return nil, invalidLogin
	}
	q.uid = id
	if err = q.exec("DELETE FROM login_attempts WHERE key_hash=$1", key); err != nil {
		return nil, err
	}
	s, csrf := secret(), secret()
	if err = q.exec("INSERT INTO sessions(id,user_id,token_hash,csrf_hash,expires_at) VALUES(gen_random_uuid(),$1,$2,$3,clock_timestamp()+interval '12 hours')", id, digest(s), digest(csrf)); err != nil {
		return nil, err
	}
	if err = q.audit("auth.login", id, nil); err != nil {
		return nil, err
	}
	q.set("console_session", s)
	q.set("console_csrf", csrf)
	return q.identity(csrf)
}

func (q *request) identity(csrf string) (any, error) {
	u, err := q.user(q.uid)
	return object{"user": u, "csrfToken": csrf}, err
}

func session(q *request) (any, error) {
	c := q.cookie("console_csrf")
	if !length(c, 32, 256) || !same(digest(c), q.csrf) {
		c = secret()
		if err := q.exec("UPDATE sessions SET csrf_hash=$1 WHERE id=$2", digest(c), q.sid); err != nil {
			return nil, err
		}
		q.set("console_csrf", c)
	}
	return q.identity(c)
}

func logout(q *request) (any, error) {
	if err := q.exec("DELETE FROM sessions WHERE id=$1", q.sid); err != nil {
		return nil, err
	}
	q.set("console_session", "")
	q.set("console_csrf", "")
	q.status = 204
	return nil, q.audit("auth.logout", q.uid, nil)
}
