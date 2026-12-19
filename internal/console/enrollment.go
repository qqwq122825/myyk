package console

import (
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var uidPattern = regexp.MustCompile("^[A-Za-z0-9_-]{8,64}$")

func enrollment(q *request) (any, error) {
	var v struct{ OwnerID, DeviceUID string }
	if q.decode(&v) != nil || !validID(v.OwnerID) || !uidPattern.MatchString(v.DeviceUID) {
		return nil, invalid
	}
	if q.role == "user" {
		return nil, forbidden
	}
	var active bool
	err := q.row("SELECT enabled AND (expires_at IS NULL OR expires_at>now()) FROM users u WHERE "+scope+" AND u.id=$3 FOR SHARE", q.role, q.uid, v.OwnerID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, forbidden
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, notFound
	}
	token := secret()
	id := uuid.NewString()
	var expires time.Time
	err = q.row(`INSERT INTO enrollments(id,owner_id,device_uid,token_hash,created_by,expires_at)
 VALUES($1,$2,$3,$4,$5,now()+interval '15 minutes') RETURNING expires_at`, id, v.OwnerID, v.DeviceUID, digest(token), q.uid).Scan(&expires)
	if err != nil {
		return nil, err
	}
	q.status = 201
	return object{"id": id, "owner_id": v.OwnerID, "device_uid": v.DeviceUID, "enrollment_token": token, "expires_at": expires}, q.audit("enrollment.create", id, nil)
}

func cancelEnrollment(q *request) (any, error) {
	id := q.PathValue("id")
	if !validID(id) {
		return nil, invalid
	}
	var used bool
	err := q.row("SELECT used_at IS NOT NULL FROM enrollments e JOIN users u ON e.owner_id=u.id WHERE "+scope+" AND e.id=$3 FOR UPDATE OF e", q.role, q.uid, id).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	if used {
		return nil, fail(409, "ENROLLMENT_USED", "批准已被使用")
	}
	if err = q.exec("UPDATE enrollments SET revoked_at=coalesce(revoked_at,now()) WHERE id=$1", id); err != nil {
		return nil, err
	}
	q.status = 204
	return nil, q.audit("enrollment.revoke", id, nil)
}

type registration struct {
	UID         string `json:"device_uid"`
	Model, OS   string
	Version     string `json:"app_version"`
	ABI, Locale *string
	Ref         *string `json:"apk_ref"`
	Consent     struct {
		Telemetry bool
		Policy    string `json:"policy_version"`
	}
}

func register(q *request) (any, error) {
	var v registration
	if q.decode(&v) != nil || !uidPattern.MatchString(v.UID) || !length(v.Model, 1, 64) || !length(v.OS, 1, 32) || !length(v.Version, 1, 16) || !v.Consent.Telemetry || v.Consent.Policy != "mdm-p1-v1" || v.ABI != nil && !length(*v.ABI, 0, 16) || v.Locale != nil && !length(*v.Locale, 0, 16) || v.Ref != nil && !length(*v.Ref, 0, 32) {
		return nil, invalid
	}
	if err := q.exec("SELECT pg_advisory_xact_lock(hashtextextended(current_schema()||'.device_uid.'||$1,0))", v.UID); err != nil {
		return nil, err
	}
	var id, hash string
	var live, active bool
	err := q.row(`SELECT d.id,coalesce(d.device_token_hash,''),NOT d.client_revoked AND d.deleted_at IS NULL,
 u.enabled AND (u.expires_at IS NULL OR u.expires_at>now()) FROM devices d JOIN users u ON d.owner_id=u.id WHERE device_uid=$1 FOR UPDATE OF d`, v.UID).Scan(&id, &hash, &live, &active)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	result := object{"server_time": time.Now().UTC(), "config_ttl": 300, "device_id": id, "device_token": nil}
	if live {
		dev, t := q.Header.Get("X-Device-Id"), q.Header.Get("X-Device-Token")
		if dev == "" || t == "" {
			return nil, fail(409, "ALREADY_ENROLLED", "Device UID is already enrolled")
		}
		if !active || dev != id || !same(digest(t), hash) {
			return nil, fail(401, "UNAUTHENTICATED", "Invalid device credentials")
		}
		return result, nil
	}
	approval := q.Header.Get("X-Enrollment-Token")
	if approval == "" {
		return nil, fail(403, "ENROLLMENT_REQUIRED", "A current enrollment approval is required")
	}
	var owner string
	err = q.row(`UPDATE enrollments e SET used_at=clock_timestamp() FROM users u
 WHERE e.owner_id=u.id AND u.enabled AND (u.expires_at IS NULL OR u.expires_at>now())
 AND e.token_hash=$1 AND e.device_uid=$2 AND e.used_at IS NULL AND e.revoked_at IS NULL AND e.expires_at>clock_timestamp() RETURNING e.owner_id::text`, digest(approval), v.UID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(403, "INVALID_ENROLLMENT", "Enrollment approval is unavailable")
	}
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = uuid.NewString()
	} else {
		if err = q.clearSupport(id, ""); err != nil {
			return nil, err
		}
		if q.Cache == nil || q.Cache.Del(q.ctx, q.lease(id)).Err() != nil {
			return nil, noCache
		}
	}
	token := secret()
	err = q.exec(`INSERT INTO devices(id,owner_id,device_uid,device_token_hash,model,version,app_version,abi,locale,apk_ref,consent_policy,consent_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'mdm-p1-v1',now())
 ON CONFLICT(device_uid) DO UPDATE SET owner_id=$2,device_token_hash=$4,model=$5,version=$6,app_version=$7,abi=$8,locale=$9,apk_ref=$10,
 client_revoked=false,deleted_at=NULL,online=false,last_seen_at=NULL,consent_policy='mdm-p1-v1',consent_at=now()`, id, owner, v.UID, digest(token), v.Model, v.OS, v.Version, v.ABI, v.Locale, v.Ref)
	result["device_id"] = id
	result["device_token"] = token
	return result, err
}

func (q *request) authenticateDevice() error {
	id, t := q.Header.Get("X-Device-Id"), q.Header.Get("X-Device-Token")
	deny := fail(401, "DEVICE_UNAUTHORIZED", "设备凭证无效")
	if !length(id, 1, 128) || !length(t, 1, 256) || len(q.Header.Values("X-Device-Id")) != 1 || len(q.Header.Values("X-Device-Token")) != 1 {
		return deny
	}
	var hash string
	err := q.row(`SELECT d.device_token_hash FROM devices d JOIN users u ON u.id=d.owner_id
 WHERE d.id=$1 AND d.deleted_at IS NULL AND NOT d.client_revoked AND d.device_token_hash IS NOT NULL AND u.enabled AND (u.expires_at IS NULL OR u.expires_at>now()) FOR UPDATE OF d`, id).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return deny
	}
	if err != nil {
		return err
	}
	if !same(digest(t), hash) {
		return deny
	}
	for _, target := range q.URL.Query()["device_id"] {
		if target != id {
			return fail(403, "DEVICE_FORBIDDEN", "设备目标不匹配")
		}
	}
	q.device = id
	return nil
}

func revoke(q *request) (any, error) {
	id, e := q.lockDevice()
	if e != nil {
		return nil, e
	}
	if q.Cache == nil || q.Cache.Del(q.ctx, q.lease(id)).Err() != nil {
		return nil, noCache
	}
	if e = q.clearSupport(id, ""); e != nil {
		return nil, e
	}
	if e = q.exec("UPDATE devices SET client_revoked=true,device_token_hash=NULL,online=false WHERE id=$1", id); e != nil {
		return nil, e
	}
	q.status = 204
	return nil, q.audit("device.revoke", id, nil)
}
