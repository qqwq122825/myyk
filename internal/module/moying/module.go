package moying

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"ykgo.local/core/internal/module"
)

// Moying is the device channel module for the existing Android client:
// /io/ engine.io v3 text frames (AES payloads), command dispatch over Redis
// and the small HTTP surface the client calls before opening the channel.
type Moying struct {
	log    *slog.Logger
	pg     *pgxpool.Pool
	rdb    *redis.Client
	schema string

	mu      sync.RWMutex
	byConn  map[string]string      // conn id -> device id
	conns   map[string]module.Conn // device id -> conn
	subOnce sync.Once
}

func init() { module.Register(&Moying{}) }

func (*Moying) Name() string { return "moying" }

func (m *Moying) Init(d module.Deps) error {
	m.log = d.Logger
	m.pg = d.PG
	m.rdb = d.Redis
	m.byConn = map[string]string{}
	m.conns = map[string]module.Conn{}
	if m.pg != nil {
		if err := m.pg.QueryRow(context.Background(), `SELECT current_schema()`).Scan(&m.schema); err != nil {
			return err
		}
	}
	if m.schema == "" {
		m.schema = "public"
	}
	return nil
}

func (*Moying) Migrations() []module.Migration {
	return []module.Migration{{
		Version: "001.sql",
		SQL: `CREATE TABLE IF NOT EXISTS moying_frames (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  device_id text NOT NULL,
  bytes integer NOT NULL DEFAULT 0,
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS moying_frames_device ON moying_frames(device_id, at DESC);`,
	}}
}

func (m *Moying) Workers() []module.Worker { return []module.Worker{sweeper{m}} }

type sweeper struct{ m *Moying }

func (sweeper) Name() string           { return "moying.sweep" }
func (sweeper) Every() time.Duration   { return 30 * time.Second }
func (sweeper) Timeout() time.Duration { return 5 * time.Second }
func (s sweeper) Run(ctx context.Context) error {
	s.m.sweepOffline(ctx)
	return nil
}

// ---------------------------------------------------------------- WS

func (m *Moying) WebSockets(ws module.WS) {
	m.subscribe()
	ws.Upgrade("/io/", module.WSConfig{
		MaxFrameBytes: 1 << 20,
		TextFrames:    true,
		ReadTimeout:   90 * time.Second,
		Heartbeat:     25 * time.Second,
	}, module.WSHooks{OnConnect: m.onConnect, OnText: m.onText, OnClose: m.onClose})
}

func (m *Moying) onConnect(c module.Conn) {
	open := map[string]any{
		"pingInterval": 45000,
		"pingTimeout":  30000,
		"sid":          c.ID(),
		"upgrades":     []string{},
	}
	b, _ := json.Marshal(open)
	_ = c.SendText(append([]byte("0"), b...))
	_ = c.SendText([]byte("40"))
}

func (m *Moying) onClose(c module.Conn, err error) {
	m.mu.Lock()
	dev := m.byConn[c.ID()]
	delete(m.byConn, c.ID())
	if dev != "" && m.conns[dev] != nil && m.conns[dev].ID() == c.ID() {
		delete(m.conns, dev)
	}
	m.mu.Unlock()
	if dev != "" {
		m.setOnline(context.Background(), dev, false)
		m.log.Info("moying device offline", "device", dev)
	}
}

func (m *Moying) onText(c module.Conn, data []byte) {
	text := string(data)
	switch {
	case text == "2":
		_ = c.SendText([]byte("3"))
	case text == "40":
		// namespace connected; the client sends login next
	case strings.HasPrefix(text, "42"):
		var arr []json.RawMessage
		if json.Unmarshal([]byte(text[2:]), &arr) != nil || len(arr) == 0 {
			return
		}
		var ev string
		if json.Unmarshal(arr[0], &ev) != nil {
			return
		}
		switch ev {
		case "login":
			if len(arr) > 1 {
				var id string
				if json.Unmarshal(arr[1], &id) == nil {
					m.bind(c, id)
				}
			}
		case "enc msg":
			if len(arr) < 2 {
				return
			}
			var enc string
			if json.Unmarshal(arr[1], &enc) != nil {
				return
			}
			plain, err := Decrypt(enc)
			if err != nil {
				m.log.Debug("moying decrypt failed", "err", err)
				return
			}
			var msg struct {
				Action string          `json:"action"`
				Data   json.RawMessage `json:"data"`
			}
			if json.Unmarshal(plain, &msg) != nil {
				return
			}
			m.handleAction(c, msg.Action, msg.Data)
		}
	}
}

func (m *Moying) bind(c module.Conn, device string) {
	if device == "" {
		return
	}
	m.mu.Lock()
	old := m.byConn[c.ID()]
	m.byConn[c.ID()] = device
	if prev := m.conns[device]; prev != nil && prev.ID() != c.ID() {
		_ = prev.Close(1000, "replaced")
	}
	m.conns[device] = c
	m.mu.Unlock()
	if old != "" && old != device {
		m.setOnline(context.Background(), old, false)
	}
	m.log.Info("moying device online", "device", device)
}

func (m *Moying) handleAction(c module.Conn, action string, raw json.RawMessage) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch action {
	case "deviceOnline":
		var d deviceOnlineData
		if json.Unmarshal(raw, &d) != nil {
			return
		}
		if d.DeviceID == "" {
			m.mu.RLock()
			d.DeviceID = m.byConn[c.ID()]
			m.mu.RUnlock()
		}
		if d.DeviceID != "" && d.DeviceID != m.deviceOf(c) {
			m.bind(c, d.DeviceID)
		}
		var info deviceInfo
		if len(d.DeviceInfo) > 0 {
			_ = json.Unmarshal(d.DeviceInfo, &info)
		}
		info.DeviceID = d.DeviceID
		if info.Pkg == "" {
			info.Pkg = d.Pkg
		}
		info.Raw = raw
		if err := m.upsertDevice(ctx, info, true); err != nil {
			m.log.Warn("moying upsert failed", "err", err)
		}
	case "permissions":
		var p struct {
			Granted []string `json:"granted"`
		}
		if json.Unmarshal(raw, &p) == nil {
			m.setAccessible(ctx, m.deviceOf(c), p.Granted)
		}
	case "screenshot":
		var s struct {
			Img string `json:"img"`
			W   int    `json:"w"`
			H   int    `json:"h"`
		}
		if json.Unmarshal(raw, &s) == nil && s.Img != "" {
			m.saveFrame(ctx, m.deviceOf(c), s.Img, s.W, s.H)
		}
	}
}

func (m *Moying) deviceOf(c module.Conn) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.byConn[c.ID()]
}

// ---------------------------------------------------------------- commands

func (m *Moying) subscribe() {
	m.subOnce.Do(func() {
		if m.rdb == nil {
			return
		}
		sub := m.rdb.Subscribe(context.Background(), m.cmdChannel())
		go func() {
			for msg := range sub.Channel() {
				var cmd struct {
					Device string          `json:"device"`
					Action string          `json:"action"`
					Data   json.RawMessage `json:"data"`
				}
				if json.Unmarshal([]byte(msg.Payload), &cmd) != nil || cmd.Device == "" || cmd.Action == "" {
					continue
				}
				m.mu.RLock()
				c := m.conns[cmd.Device]
				m.mu.RUnlock()
				if c == nil {
					continue
				}
				frame, err := commandFrame(cmd.Action, cmd.Data)
				if err != nil {
					continue
				}
				_ = c.SendText(frame)
			}
		}()
	})
}

// ---------------------------------------------------------------- HTTP

func (m *Moying) Routes(r module.Router) {
	r.HandleFunc("POST /api/client/register", m.httpRegister)
	r.HandleFunc("POST /api/client/online", m.httpOnline)
	r.HandleFunc("POST /api/device/screenshot", m.httpScreenshot)
	r.HandleFunc("POST /api/device/screenshot-session", m.httpScreenshotSession)
	r.HandleFunc("POST /api/device_log", m.httpDeviceLog)
	r.HandleFunc("GET /adv.php", m.httpAdv)
}

func (m *Moying) publishCommand(device, action string, data json.RawMessage) error {
	if m.rdb == nil {
		return errors.New("redis unavailable")
	}
	payload, _ := json.Marshal(map[string]any{"device": device, "action": action, "data": data})
	return m.rdb.Publish(context.Background(), m.cmdChannel(), payload).Err()
}

// commandFrame builds the engine.io text frame the client expects:
// 42["new_msg", AES({action, data})].
func commandFrame(action string, data json.RawMessage) ([]byte, error) {
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	inner, err := json.Marshal(map[string]any{"action": action, "data": data})
	if err != nil {
		return nil, err
	}
	frame, err := json.Marshal([]string{"new_msg", Encrypt(inner)})
	if err != nil {
		return nil, err
	}
	return append([]byte("42"), frame...), nil
}
