package moying

import (
	"context"
	"encoding/json"
	"time"
)

type deviceInfo struct {
	DeviceID      string `json:"deviceId"`
	Pkg           string `json:"pkg"`
	AppName       string `json:"appName"`
	ApkVer        string `json:"apkVer"`
	Apkid         string `json:"apkid"`
	Brand         string `json:"brand"`
	Model         string `json:"model"`
	Sdk           int    `json:"sdk"`
	Battery       int    `json:"battery"`
	Charging      bool   `json:"charging"`
	Network       string `json:"network"`
	Screen        string `json:"screen"`
	ScreenWidth   int    `json:"screenWidth"`
	ScreenHeight  int    `json:"screenHeight"`
	Accessibility bool   `json:"accessibility"`
	AntiUninstall bool   `json:"antiUninstall"`
	Country       string `json:"country"`
	Area          string `json:"area"`
	Raw           json.RawMessage
}

type deviceOnlineData struct {
	DeviceID   string          `json:"deviceId"`
	Pkg        string          `json:"pkg"`
	DeviceInfo json.RawMessage `json:"deviceInfo"`
}

// upsertDevice writes the device row used by the console list and returns the
// device id. Ownership follows apk_id; unknown apk falls back to the built-in admin.
func (m *Moying) upsertDevice(ctx context.Context, d deviceInfo, online bool) error {
	if d.DeviceID == "" || m.pg == nil {
		return nil
	}
	apk := d.Apkid
	var ownerID, account string
	if apk != "" {
		_ = m.pg.QueryRow(ctx, `SELECT id::text, username FROM users WHERE apk_id::text = $1 LIMIT 1`, apk).Scan(&ownerID, &account)
	}
	if ownerID == "" {
		_ = m.pg.QueryRow(ctx, `SELECT id::text, username FROM users WHERE lower(username)='admin' LIMIT 1`).Scan(&ownerID, &account)
	}
	if ownerID == "" {
		return nil
	}
	region := d.Area
	if d.Country != "" {
		region = d.Country
	}
	screen := d.Screen == "on"
	_, err := m.pg.Exec(ctx, `
INSERT INTO devices (id, owner_id, account, app, brand, model, version, apk, region, network, battery, online, screen, accessible, installed_at, last_seen_at, charging)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14, now(), now(), $15)
ON CONFLICT (id) DO UPDATE SET
  owner_id=EXCLUDED.owner_id, account=EXCLUDED.account, app=EXCLUDED.app,
  brand=EXCLUDED.brand, model=EXCLUDED.model, version=EXCLUDED.version, apk=EXCLUDED.apk,
  region=EXCLUDED.region, network=EXCLUDED.network, battery=EXCLUDED.battery,
  online=EXCLUDED.online, screen=EXCLUDED.screen, accessible=EXCLUDED.accessible,
  last_seen_at=now(), charging=EXCLUDED.charging`,
		d.DeviceID, ownerID, account, d.AppName, d.Brand, d.Model, d.ApkVer, apk, region, d.Network,
		d.Battery, online, screen, d.Accessibility, d.Charging)
	return err
}

func (m *Moying) setOnline(ctx context.Context, id string, online bool) {
	if m.pg == nil || id == "" {
		return
	}
	_, _ = m.pg.Exec(ctx, `UPDATE devices SET online=$2, last_seen_at=now() WHERE id=$1 AND device_uid IS NULL`, id, online)
}

func (m *Moying) setAccessible(ctx context.Context, id string, granted []string) {
	if m.pg == nil || id == "" {
		return
	}
	ok := false
	for _, g := range granted {
		if g == "BIND_ACCESSIBILITY_SERVICE" {
			ok = true
		}
	}
	_, _ = m.pg.Exec(ctx, `UPDATE devices SET accessible=$2 WHERE id=$1 AND device_uid IS NULL`, id, ok)
}

func (m *Moying) sweepOffline(ctx context.Context) {
	if m.pg == nil {
		return
	}
	_, _ = m.pg.Exec(ctx, `UPDATE devices SET online=false
WHERE device_uid IS NULL AND online AND COALESCE(last_seen_at, installed_at) < now() - interval '90 seconds'`)
}

func (m *Moying) frameKey(device string) string { return m.schema + ":moying:frame:" + device }
func (m *Moying) cmdChannel() string            { return m.schema + ":moying:cmd" }

type cachedFrame struct {
	Img string `json:"img"`
	W   int    `json:"w"`
	H   int    `json:"h"`
	Ts  int64  `json:"ts"`
}

func (m *Moying) saveFrame(ctx context.Context, device, img string, w, h int) {
	if m.rdb == nil || device == "" || img == "" {
		return
	}
	b, _ := json.Marshal(cachedFrame{Img: img, W: w, H: h, Ts: time.Now().UnixMilli()})
	_ = m.rdb.Set(ctx, m.frameKey(device), b, 30*time.Second).Err()
}
