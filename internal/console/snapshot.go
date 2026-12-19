package console

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"github.com/jackc/pgx/v5"
	_ "golang.org/x/image/webp"
)

var badImage = fail(422, "INVALID_FRAME", "图像解码或格式校验失败")
var noImage = fail(404, "FRAME_NOT_FOUND", "无可用支持快照")
var noStorage = fail(503, "STORAGE_UNAVAILABLE", "私有存储暂不可用")
var safeKey = regexp.MustCompile(`^frames/[A-Za-z0-9_-]{1,128}/[a-f0-9-]{36}/[0-9]{8}T[0-9]{6}Z\.(jpg|webp)$`)
var decoding = make(chan struct{}, 1)

func objects(key string) (*os.Root, error) {
	dir := os.Getenv("YK_OBJECT_ROOT")
	if !safeKey.MatchString(key) || !filepath.IsAbs(dir) || filepath.Clean(dir) == "/" {
		return nil, noStorage
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, noStorage
	}
	return os.OpenRoot(dir)
}

func removeObject(key string) {
	if root, err := objects(key); err == nil {
		defer root.Close()
		_ = root.Remove(key)
	}
}

func storeObject(key string, b []byte) error {
	root, err := objects(key)
	if err != nil {
		return noStorage
	}
	defer root.Close()
	if root.MkdirAll(path.Dir(key), 0700) != nil {
		return noStorage
	}
	f, err := root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return noStorage
	}
	_, err = f.Write(b)
	if f.Close() != nil || err != nil {
		_ = root.Remove(key)
		return noStorage
	}
	return nil
}

func sanitize(body []byte, media string, limit int64) ([]byte, error) {
	decoding <- struct{}{}
	defer func() { <-decoding }()
	config, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || "image/"+format != media || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 16_000_000 {
		return nil, badImage
	}
	im, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, badImage
	}
	var buf bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 90})
	} else {
		err = nativewebp.Encode(&buf, im, nil)
	}
	if err != nil || int64(buf.Len()) > limit {
		return nil, badImage
	}
	return buf.Bytes(), nil
}

func upload(q *request) (any, error) {
	if err := q.rate("frame", 3, 1); err != nil {
		return nil, err
	}
	kind, _, _ := strings.Cut(q.Header.Get("Content-Type"), ";")
	media := strings.ToLower(strings.TrimSpace(kind))
	limit := map[string]int64{"image/jpeg": 3 << 20, "image/webp": 2 << 20}[media]
	if limit == 0 {
		return nil, badImage
	}
	if q.Header.Get("X-Capture-Consent") != "true" || q.Header.Get("X-Sensitive-Screen") != "false" || len(q.Header.Values("X-Capture-Consent")) != 1 || len(q.Header.Values("X-Sensitive-Screen")) != 1 {
		return nil, fail(403, "CAPTURE_CONSENT_REQUIRED", "需要本次非敏感画面的明确同意")
	}
	token := q.Header.Get("X-Support-Token")
	deny := fail(403, "SUPPORT_CONSENT_REQUIRED", "需要有效的支持同意")
	if !length(token, 1, 256) {
		return nil, deny
	}
	var sid, status string
	var active bool
	err := q.row(`SELECT id::text,status,least(expires_at,viewer_until)>clock_timestamp() FROM support_sessions
 WHERE device_id=$1 AND token_hash=$2 AND consent_at IS NOT NULL AND status IN ('consented','captured') FOR UPDATE`, q.device, digest(token)).Scan(&sid, &status, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, deny
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, expired
	}
	b, err := io.ReadAll(io.LimitReader(q.Body, limit+1))
	if err != nil || len(b) == 0 {
		return nil, badImage
	}
	if int64(len(b)) > limit {
		return nil, fail(413, "FRAME_TOO_LARGE", "图像超过允许大小")
	}
	fp := fingerprint(object{"support_id": sid, "media_type": media, "body_sha256": digest(string(b))})
	return q.once("frame", fp, 204, func() (object, error) {
		if status != "consented" {
			return nil, fail(409, "SNAPSHOT_ALREADY_CAPTURED", "每次支持会话只允许一张快照")
		}
		clean, e := sanitize(b, media, limit)
		if e != nil {
			return nil, e
		}
		t := time.Now().UTC()
		ext := ".jpg"
		if media == "image/webp" {
			ext = ".webp"
		}
		key := "frames/" + q.device + "/" + sid + "/" + t.Format("20060102T150405Z") + ext
		if e = storeObject(key, clean); e != nil {
			return nil, e
		}
		q.rollback = append(q.rollback, func() { removeObject(key) })
		tag, e := q.tx.Exec(q.ctx, "UPDATE support_sessions SET status='captured' WHERE id=$1 AND status='consented' AND least(expires_at,viewer_until)>clock_timestamp()", sid)
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() != 1 {
			return nil, expired
		}
		return nil, q.exec("INSERT INTO frames(id,device_id,support_id,object_key,sha256,media_type,bytes,captured_at) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7)", q.device, sid, key, digest(string(clean)), media, len(clean), t)
	})
}

func snapshot(q *request) (any, error) {
	id, err := q.lockDevice()
	if err != nil {
		return nil, err
	}
	sid := q.URL.Query().Get("support_id")
	if sid != "" && !validID(sid) {
		return nil, invalid
	}
	var key, media, hash string
	var until time.Time
	err = q.row(`SELECT f.object_key,f.media_type,f.sha256,least(s.expires_at,s.viewer_until)
 FROM frames f JOIN support_sessions s ON s.id=f.support_id JOIN devices d ON d.id=f.device_id
 WHERE f.device_id=$1 AND s.device_id=d.id AND NOT d.client_revoked AND s.status='captured' AND s.requested_by=$2
 AND least(s.expires_at,s.viewer_until)>clock_timestamp() AND ($3::text='' OR s.id::text=$3) ORDER BY f.captured_at DESC LIMIT 1`, id, q.uid, sid).Scan(&key, &media, &hash, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, noImage
	}
	if err != nil {
		return nil, err
	}
	root, err := objects(key)
	if err != nil {
		return nil, noImage
	}
	defer root.Close()
	f, err := root.Open(key)
	if err != nil {
		return nil, noImage
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 3<<20+1))
	if err != nil || !same(hash, digest(string(b))) || !time.Now().Before(until) {
		return nil, noImage
	}
	q.headers.Set("Content-Type", media)
	q.headers.Set("Cache-Control", "private, no-store")
	q.headers.Set("X-Support-Expires-At", until.Format(time.RFC3339Nano))
	q.raw = b
	return nil, nil
}
