package console

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var expired = fail(409, "SUPPORT_EXPIRED", "支持会话已过期")

func (q *request) clearSupport(id, sid string) error {
	if err := q.exec("UPDATE support_sessions SET status='denied',token_hash=NULL WHERE device_id=$1 AND ($2::text='' OR id::text=$2) AND status<>'denied'", id, sid); err != nil {
		return err
	}
	rows, err := q.tx.Query(q.ctx, "DELETE FROM frames WHERE device_id=$1 AND ($2::text='' OR support_id::text=$2) RETURNING object_key", id, sid)
	if err != nil {
		return err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, key := range keys {
		q.commit = append(q.commit, func() { removeObject(key) })
	}
	return nil
}

func support(q *request) (any, error) {
	id, err := q.lockDevice()
	if err != nil {
		return nil, err
	}
	if q.Method == "DELETE" {
		if err = q.clearSupport(id, ""); err != nil {
			return nil, err
		}
		q.status = 204
		return nil, q.audit("support.end", id, nil)
	}
	if q.Cache == nil {
		return nil, noCache
	}
	up, err := q.Cache.Exists(q.ctx, q.lease(id)).Result()
	if err != nil {
		return nil, noCache
	}
	var revoked bool
	if err = q.row("SELECT client_revoked FROM devices WHERE id=$1", id).Scan(&revoked); err != nil {
		return nil, err
	}
	if up == 0 || revoked {
		return nil, fail(409, "DEVICE_OFFLINE", "设备不在线或接入已撤销")
	}
	if err = q.clearSupport(id, ""); err != nil {
		return nil, err
	}
	sid := uuid.NewString()
	var until time.Time
	err = q.row(`INSERT INTO support_sessions(id,device_id,requested_by,expires_at,viewer_until)
 VALUES($1,$2,$3,clock_timestamp()+interval '5 minutes',clock_timestamp()+interval '30 seconds') RETURNING expires_at`, sid, id, q.uid).Scan(&until)
	if err != nil {
		return nil, err
	}
	q.status = 201
	return object{"id": sid, "expires_at": until}, q.audit("support.request", sid, nil)
}

func viewer(q *request) (any, error) {
	id, err := q.lockDevice()
	if err != nil {
		return nil, err
	}
	sid := q.PathValue("sid")
	if !validID(sid) {
		return nil, invalid
	}
	if q.Method == "DELETE" {
		q.status = 204
		err = q.row("SELECT id::text FROM support_sessions WHERE device_id=$1 AND id=$2 AND requested_by=$3 AND status<>'denied' FOR UPDATE", id, sid, q.uid).Scan(&sid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err = q.clearSupport(id, sid); err != nil {
			return nil, err
		}
		return nil, q.audit("support.viewer_closed", sid, nil)
	}
	var status string
	var until time.Time
	err = q.row(`UPDATE support_sessions SET viewer_until=least(expires_at,clock_timestamp()+interval '30 seconds')
 WHERE device_id=$1 AND id=$2 AND requested_by=$3 AND status IN('pending','consented','captured')
 AND least(expires_at,viewer_until)>clock_timestamp() RETURNING status,viewer_until`, id, sid, q.uid).Scan(&status, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(409, "VIEWER_ENDED", "申请已失效或不属于当前查看者")
	}
	return object{"status": status, "viewer_until": until}, err
}

func consent(q *request) (any, error) {
	var v struct {
		ID                string `json:"support_id"`
		Allow, Foreground *bool
		Sensitive         *bool `json:"sensitive_screen"`
	}
	if q.decode(&v) != nil || !validID(v.ID) || v.Allow == nil || v.Foreground == nil || v.Sensitive == nil {
		return nil, invalid
	}
	var status string
	var until time.Time
	var active bool
	err := q.row("SELECT status,expires_at,least(expires_at,viewer_until)>clock_timestamp() FROM support_sessions WHERE device_id=$1 AND id=$2 FOR UPDATE", q.device, v.ID).Scan(&status, &until, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, expired
	}
	if status != "pending" {
		return nil, fail(409, "SUPPORT_CONFLICT", "支持会话已处理")
	}
	allowed := *v.Allow && *v.Foreground && !*v.Sensitive
	var token, hash any
	status = "denied"
	if allowed {
		s := secret()
		token = s
		hash = digest(s)
		status = "consented"
	}
	if err = q.exec("UPDATE support_sessions SET status=$1,token_hash=$2,consent_at=CASE WHEN $3 THEN clock_timestamp() END WHERE id=$4", status, hash, allowed, v.ID); err != nil {
		return nil, err
	}
	return object{"support_token": token, "expires_at": until}, q.audit("support.consent", v.ID, object{"allowed": allowed})
}
