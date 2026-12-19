package console

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/redis/go-redis/v9"
)

// deviceCommand forwards one panel action to the device channel. The actual
// socket lives in the ws process; delivery goes through Redis Pub/Sub.
func deviceCommand(q *request) (any, error) {
	id := q.PathValue("id")
	var ok bool
	if err := q.row(`SELECT true FROM devices d WHERE `+deviceScope+` AND d.deleted_at IS NULL AND d.id=$3`, q.role, q.uid, id).Scan(&ok); err != nil {
		return nil, notFound
	}
	var body struct {
		Action string          `json:"action"`
		Data   json.RawMessage `json:"data"`
	}
	if err := q.decode(&body); err != nil {
		return nil, err
	}
	if len(body.Action) == 0 || len(body.Action) > 64 {
		return nil, fail(422, "VALIDATION_ERROR", "指令名不合法")
	}
	data := body.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	payload, _ := json.Marshal(map[string]any{"device": id, "action": body.Action, "data": data})
	if q.Cache == nil {
		return nil, noCache
	}
	if err := q.Cache.Publish(q.ctx, q.Schema+":moying:cmd", payload).Err(); err != nil {
		return nil, noCache
	}
	return map[string]any{"sent": body.Action}, nil
}

// deviceFrame returns the most recent frame the device pushed over its channel.
func deviceFrame(q *request) (any, error) {
	id := q.PathValue("id")
	var ok bool
	if err := q.row(`SELECT true FROM devices d WHERE `+deviceScope+` AND d.deleted_at IS NULL AND d.id=$3`, q.role, q.uid, id).Scan(&ok); err != nil {
		return nil, notFound
	}
	if q.Cache == nil {
		return nil, noCache
	}
	raw, err := q.Cache.Get(q.ctx, q.Schema+":moying:frame:"+id).Bytes()
	if errors.Is(err, redis.Nil) {
		return map[string]any{"img": "", "w": 0, "h": 0}, nil
	}
	if err != nil {
		return nil, noCache
	}
	var frame map[string]any
	if json.Unmarshal(raw, &frame) != nil {
		return map[string]any{"img": "", "w": 0, "h": 0}, nil
	}
	if strings.HasPrefix(id, "") {
		frame["id"] = id
	}
	return frame, nil
}
