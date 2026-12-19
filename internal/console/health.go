package console

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (q *request) rate(route string, limit, window int) error {
	if q.Cache == nil {
		return noCache
	}
	key := q.Schema + ":rate:" + route + ":" + q.device
	v, err := q.Cache.Eval(q.ctx, `local n=redis.call("INCR",KEYS[1])
 if n==1 then redis.call("EXPIRE",KEYS[1],ARGV[1]) end
 return {n,redis.call("PTTL",KEYS[1])}`, []string{key}, window).Int64Slice()
	if err != nil || len(v) != 2 {
		return noCache
	}
	if v[0] > int64(limit) {
		q.headers.Set("Retry-After", strconv.Itoa(max(1, int(v[1]+999)/1000)))
		return fail(429, "RATE_LIMITED", "Device request rate exceeded")
	}
	return nil
}

func online(q *request) (any, error) {
	var v struct {
		Battery  *int
		Charging *bool
		Network  *string
		Screen   *bool   `json:"screen_on"`
		Version  *string `json:"app_version"`
		TS       *time.Time
	}
	if q.decode(&v) != nil || v.Battery != nil && (*v.Battery < 0 || *v.Battery > 100) || v.Network != nil && !slices.Contains([]string{"wifi", "mobile", "ethernet", "none"}, *v.Network) || v.Version != nil && !length(*v.Version, 1, 16) {
		return nil, invalid
	}
	if err := q.rate("online", 60, 60); err != nil {
		return nil, err
	}
	err := q.exec(`UPDATE devices SET last_seen_at=now(),online=true,battery=coalesce($2,battery),charging=coalesce($3,charging),network=coalesce($4,network),screen=coalesce($5,screen),app_version=coalesce($6,app_version) WHERE id=$1`, q.device, v.Battery, v.Charging, v.Network, v.Screen, v.Version)
	if err != nil {
		return nil, err
	}
	key := q.lease(q.device)
	if q.Cache.Set(q.ctx, key, "1", 90*time.Second).Err() != nil {
		return nil, noCache
	}
	q.rollback = append(q.rollback, func() { q.Cache.Del(q.ctx, key) })
	q.status = 204
	return nil, nil
}

var nonnegative = regexp.MustCompile("^(0|[1-9][0-9]*)$")

func state(q *request) (any, error) {
	var v struct{ State map[string]json.RawMessage }
	if q.decode(&v) != nil || v.State == nil {
		return nil, invalid
	}
	for k, n := range v.State {
		if !slices.Contains([]string{"uptime_seconds", "storage_free_bytes", "memory_available_bytes"}, k) || len(n) > 131072 || !nonnegative.Match(n) {
			return nil, invalid
		}
	}
	if err := q.rate("state", 30, 60); err != nil {
		return nil, err
	}
	q.status = 204
	return nil, q.exec("UPDATE devices SET state=$1 WHERE id=$2", v.State, q.device)
}

func fingerprint(v any) string { b, _ := json.Marshal(v); return digest(string(b)) }
func config(q *request) (any, error) {
	var pending object
	err := q.row(`SELECT jsonb_build_object('id',id,'expires_at',expires_at) FROM support_sessions
 WHERE device_id=$1 AND status='pending' AND least(expires_at,viewer_until)>clock_timestamp() ORDER BY created_at DESC LIMIT 1`, q.device).Scan(&pending)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	data := object{"flags": object{"telemetry_enabled": true, "keepalive_interval": 60, "support_snapshots_enabled": true}, "templates": []any{}, "ttl": 300, "support_request": pending}
	tag := `"` + fingerprint(object{"device_id": q.device, "config": object{"ok": true, "data": data}}) + `"`
	q.headers.Set("ETag", tag)
	q.headers.Set("Vary", "X-Device-Id, X-Device-Token")
	for _, t := range strings.Split(q.Header.Get("If-None-Match"), ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == tag {
			q.status = 304
			break
		}
	}
	return data, nil
}

// The row lock acquired by authenticateDevice serializes idempotency checks.
func (q *request) once(route, hash string, status int, run func() (object, error)) (any, error) {
	key := q.Header.Get("X-Idempotency-Key")
	if !length(key, 1, 64) {
		return nil, invalid
	}
	key = digest(key)
	if err := q.exec("DELETE FROM client_idempotency WHERE device_id=$1 AND route=$2 AND key_hash=$3 AND expires_at<=now()", q.device, route, key); err != nil {
		return nil, err
	}
	var old string
	var response object
	err := q.row("SELECT request_hash,response_data FROM client_idempotency WHERE device_id=$1 AND route=$2 AND key_hash=$3", q.device, route, key).Scan(&old, &response)
	q.status = status
	if err == nil {
		if !same(old, hash) {
			return nil, fail(409, "IDEMPOTENCY_CONFLICT", "幂等键与请求不匹配")
		}
		return response["data"], nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	data, err := run()
	if err != nil {
		return nil, err
	}
	if status != 204 {
		response = object{"ok": true, "data": data}
	}
	err = q.exec(`INSERT INTO client_idempotency(device_id,route,key_hash,request_hash,response_status,response_data,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,now()+interval '24 hours')`, q.device, route, key, hash, status, response)
	return data, err
}

type event struct {
	UID     string            `json:"event_uid"`
	Kind    string            `json:"kind"`
	At      time.Time         `json:"at"`
	Payload map[string]string `json:"payload"`
}

func events(q *request) (any, error) {
	var v struct {
		Events []event `json:"events"`
	}
	if q.decode(&v) != nil || len(v.Events) < 1 || len(v.Events) > 200 {
		return nil, invalid
	}
	for i := range v.Events {
		e := &v.Events[i]
		if !length(e.UID, 1, 64) || e.At.IsZero() || e.Kind != "agent_started" && e.Kind != "health_check" {
			return nil, invalid
		}
		if e.Payload == nil {
			e.Payload = map[string]string{}
		}
		for k, val := range e.Payload {
			if !(k == "version" && length(val, 0, 16) || k == "status" && slices.Contains([]string{"ok", "warning", "error"}, val)) {
				return nil, invalid
			}
		}
	}
	if err := q.rate("event", 10, 60); err != nil {
		return nil, err
	}
	return q.once("event", fingerprint(v), 202, func() (object, error) {
		if err := q.exec("SELECT pg_advisory_xact_lock(hashtextextended(current_schema()||'.event_partitions',0))"); err != nil {
			return nil, err
		}
		if err := q.exec("SELECT ensure_events_partition(now())"); err != nil {
			return nil, err
		}
		count := 0
		for _, e := range v.Events {
			tag, err := q.tx.Exec(q.ctx, `WITH added AS (INSERT INTO event_identities(device_id,event_uid) VALUES($1,$2)
 ON CONFLICT DO NOTHING RETURNING device_id,event_uid)
 INSERT INTO events(device_id,event_uid,kind,at,payload) SELECT device_id,event_uid,$3,$4,$5 FROM added`, q.device, e.UID, e.Kind, e.At, e.Payload)
			if err != nil {
				return nil, err
			}
			count += int(tag.RowsAffected())
		}
		return object{"accepted": count, "duplicated": len(v.Events) - count}, nil
	})
}
