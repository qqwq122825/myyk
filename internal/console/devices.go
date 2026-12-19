package console

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const deviceScope = `d.owner_id IN(SELECT u.id FROM users u WHERE ` + scope + `)`

var notFound = fail(404, "NOT_FOUND", "设备不存在或无访问权限")
var badGroup = fail(400, "INVALID_GROUP", "分组名称不能为空")

func (q *request) lockDevice() (string, error) {
	id := q.PathValue("id")
	err := q.row("SELECT d.id FROM devices d WHERE "+deviceScope+" AND d.deleted_at IS NULL AND d.id=$3 FOR UPDATE", q.role, q.uid, id).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", notFound
	}
	return id, err
}

func (q *request) lease(id string) string { return q.Schema + ":online:" + id }
func (q *request) inventory(id, after string, limit int) ([]object, error) {
	sql := `SELECT jsonb_build_object(
 'id',d.id,'ownerId',d.owner_id,'account',u.username,'apkId',u.apk_id,
 'remark',d.remark,'memo',d.memo,'app',d.app,'brand',d.brand,'model',d.model,
 'version',d.version,'apk',d.apk,'region',d.region,'network',d.network,'battery',d.battery,
 'online',d.online,'screen',d.screen,'accessible',d.accessible,'injected',d.injected,
 'important',d.important,'followUp',d.follow_up,'installedAt',to_char(d.installed_at,'YYYY-MM-DD"T"HH24:MI:SS.MS"+00:00"'),
 'latency',d.latency,'group',d.group_name,'ip',host(d.ip)), d.device_uid IS NOT NULL,d.client_revoked
 FROM devices d JOIN users u ON u.id=d.owner_id WHERE d.deleted_at IS NULL AND ` + scope +
		` AND ($3::text='' OR d.id=$3) AND d.id>$4 ORDER BY d.id LIMIT NULLIF($5::int,0)`
	rows, err := q.tx.Query(q.ctx, sql, q.role, q.uid, id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []object{}
	var indexes []int
	var keys []string
	for rows.Next() {
		var d object
		var registered, revoked bool
		if err = rows.Scan(&d, &registered, &revoked); err != nil {
			return nil, err
		}
		if registered {
			d["online"] = false
			if !revoked {
				keys = append(keys, q.lease(d["id"].(string)))
				indexes = append(indexes, len(list))
			}
		}
		list = append(list, d)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := 0; i < len(keys); i += 512 {
		if q.Cache == nil {
			return nil, noCache
		}
		vals, e := q.Cache.MGet(q.ctx, keys[i:min(i+512, len(keys))]...).Result()
		if e != nil {
			return nil, noCache
		}
		for j, v := range vals {
			list[indexes[i+j]]["online"] = v != nil
		}
	}
	return list, nil
}

func devices(q *request) (any, error) {
	export := strings.HasSuffix(q.URL.Path, "/export")
	params := q.URL.Query()
	limit := 0
	after := ""
	if !export {
		if params.Has("limit") {
			n, e := strconv.Atoi(params.Get("limit"))
			if e != nil || n < 1 || n > 200 {
				return nil, invalid
			}
			limit = n + 1
			q.paged = true
		}
		if params.Has("after") {
			after = params.Get("after")
			if !q.paged || !length(after, 1, 128) {
				return nil, invalid
			}
		}
	}
	list, err := q.inventory("", after, limit)
	if err != nil {
		return nil, err
	}
	if export {
		rows := [][]any{{"ID", "所属", "账号", "备注", "品牌", "地区", "在线", "电量", "分组"}}
		for _, d := range list {
			rows = append(rows, []any{d["id"], d["ownerId"], d["account"], d["remark"], d["brand"], d["region"], d["online"], d["battery"], d["group"]})
		}
		q.csv("devices", rows)
		return nil, nil
	}
	if q.paged && len(list) == limit {
		list = list[:limit-1]
		last := list[len(list)-1]["id"].(string)
		q.cursor = &last
	}
	return list, nil
}

func deviceDetail(q *request) (any, error) {
	list, e := q.inventory(q.PathValue("id"), "", 1)
	if e != nil {
		return nil, e
	}
	if len(list) == 0 {
		return nil, notFound
	}
	return list[0], nil
}

func editDevice(q *request) (any, error) {
	id, err := q.lockDevice()
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if q.decode(&fields) != nil {
		return nil, invalid
	}
	bad := fail(400, "INVALID_VALUE", "请提供有效的设备编辑字段")
	if len(fields) == 0 {
		return nil, bad
	}
	values := map[string]string{}
	for k, b := range fields {
		size := map[string]int{"remark": 40, "memo": 200, "group": 20}[k]
		if string(b) == "null" {
			return nil, bad
		}
		var s string
		if size == 0 || json.Unmarshal(b, &s) != nil || !length(s, 0, size) {
			return nil, invalid
		}
		if k == "group" {
			s = strings.TrimSpace(s)
			if s == "" {
				return nil, badGroup
			}
		}
		values[k] = s
	}
	if err = q.exec(`UPDATE devices SET remark=coalesce($2::jsonb->>'remark',remark),memo=coalesce($2::jsonb->>'memo',memo),group_name=coalesce($2::jsonb->>'group',group_name) WHERE id=$1`, id, values); err != nil {
		return nil, err
	}
	if err = q.audit("device.update", id, object{"fields": slices.Sorted(maps.Keys(fields))}); err != nil {
		return nil, err
	}
	return deviceDetail(q)
}

func batch(q *request) (any, error) {
	var ids []string
	var owner, group string
	assign := strings.HasSuffix(q.URL.Path, "/assign")
	if assign {
		var in struct {
			DeviceIDs []string
			OwnerID   string
		}
		if q.decode(&in) != nil || !validID(in.OwnerID) {
			return nil, invalid
		}
		if q.role != "superadmin" {
			return nil, forbidden
		}
		ids, owner = in.DeviceIDs, in.OwnerID
		var ok bool
		if err := q.row("SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND enabled AND (expires_at IS NULL OR expires_at>now()))", owner).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, fail(400, "INVALID_OWNER", "目标所属用户不存在、停用或过期")
		}
	} else {
		var in struct {
			DeviceIDs []string
			Group     string
		}
		if q.decode(&in) != nil || !length(in.Group, 1, 20) {
			return nil, invalid
		}
		ids, group = in.DeviceIDs, strings.TrimSpace(in.Group)
		if group == "" {
			return nil, badGroup
		}
	}
	if len(ids) == 0 || len(ids) > 1000 {
		return nil, invalid
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	rows, err := q.tx.Query(q.ctx, "SELECT d.id FROM devices d WHERE d.deleted_at IS NULL AND "+deviceScope+" AND d.id=ANY($3) ORDER BY d.id FOR UPDATE", q.role, q.uid, ids)
	if err != nil {
		return nil, err
	}
	selected, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	if len(selected) != len(ids) {
		return nil, notFound
	}
	op := "device.group"
	detail := object{"deviceIds": ids}
	if assign {
		op = "device.assign"
		detail["ownerId"] = owner
		for _, id := range ids {
			if err = q.clearSupport(id, ""); err != nil {
				return nil, err
			}
		}
		err = q.exec("UPDATE devices SET owner_id=$1 WHERE id=ANY($2)", owner, ids)
	} else {
		detail["group"] = group
		err = q.exec("UPDATE devices SET group_name=$1 WHERE id=ANY($2)", group, ids)
	}
	if err != nil {
		return nil, err
	}
	return object{"updated": len(ids)}, q.audit(op, "batch", detail)
}

func clearOffline(q *request) (any, error) {
	rows, err := q.tx.Query(q.ctx, "SELECT d.id FROM devices d WHERE "+deviceScope+" AND deleted_at IS NULL ORDER BY d.id FOR UPDATE", q.role, q.uid)
	if err != nil {
		return nil, err
	}
	locked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	list, err := q.inventory("", "", 0)
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, v := range list {
		keep[v["id"].(string)] = v["online"].(bool)
	}
	ids := []string{}
	for _, id := range locked {
		if online, ok := keep[id]; ok && !online {
			ids = append(ids, id)
		}
	}
	if err = q.exec("UPDATE devices SET deleted_at=now() WHERE id=ANY($1)", ids); err != nil {
		return nil, err
	}
	return object{"removed": len(ids)}, q.audit("device.clear_offline", "batch", object{"deviceIds": ids})
}
