package moying

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"

	"ykgo.local/core/internal/module"
)

type fakeConn struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeConn) ID() string              { return "c1" }
func (f *fakeConn) Send(module.Frame) error { return nil }
func (f *fakeConn) SendText(b []byte) error {
	f.mu.Lock()
	f.sent = append(f.sent, string(b))
	f.mu.Unlock()
	return nil
}
func (f *fakeConn) SendBinary([]byte) error  { return nil }
func (f *fakeConn) Close(int, string) error  { return nil }
func (f *fakeConn) RemoteAddr() string       { return "127.0.0.1" }
func (f *fakeConn) Context() context.Context { return context.Background() }
func (f *fakeConn) Done() <-chan struct{}    { return nil }

func newMoying() *Moying {
	m := &Moying{log: slog.Default(), byConn: map[string]string{}, conns: map[string]module.Conn{}, schema: "t"}
	return m
}

func TestEngineIOHandshakeAndLogin(t *testing.T) {
	m := newMoying()
	c := &fakeConn{}
	m.onConnect(c)
	if len(c.sent) != 2 || c.sent[0][0] != '0' || c.sent[1] != "40" {
		t.Fatalf("unexpected handshake: %q", c.sent)
	}
	m.onText(c, []byte("40"))
	m.onText(c, []byte(`42["login","DEV1"]`))
	if m.deviceOf(c) != "DEV1" {
		t.Fatalf("login did not bind device: %q", m.deviceOf(c))
	}
	m.onText(c, []byte("2"))
	if c.sent[len(c.sent)-1] != "3" {
		t.Fatalf("ping not answered: %q", c.sent)
	}
}

func TestCommandFrameMatchesClientFormat(t *testing.T) {
	frame, err := commandFrame("input.tap", json.RawMessage(`{"x":1,"y":2}`))
	if err != nil {
		t.Fatal(err)
	}
	var arr []string
	if string(frame[:2]) != "42" || json.Unmarshal(frame[2:], &arr) != nil || len(arr) != 2 || arr[0] != "new_msg" {
		t.Fatalf("bad frame %s", frame)
	}
	plain, err := Decrypt(arr[1])
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Action string         `json:"action"`
		Data   map[string]any `json:"data"`
	}
	if json.Unmarshal(plain, &msg) != nil || msg.Action != "input.tap" || msg.Data["x"] != float64(1) {
		t.Fatalf("bad payload %s", plain)
	}
}

func TestDeviceOnlineBindsAndReports(t *testing.T) {
	m := newMoying()
	c := &fakeConn{}
	m.onConnect(c)
	payload := `{"action":"deviceOnline","type":"enc","data":{"deviceId":"DEV2","pkg":"android","deviceInfo":{"deviceId":"DEV2","brand":"samsung","model":"SM-G981V","battery":87,"accessibility":true,"apkVer":"4.9","appName":"love","apkid":"2"}}}`
	enc := Encrypt([]byte(payload))
	frame := []byte(`42["enc msg",` + string(mustJSON(t, enc)) + `]`)
	m.onText(c, frame)
	if m.deviceOf(c) != "DEV2" {
		t.Fatalf("deviceOnline did not bind: %q", m.deviceOf(c))
	}
}

func mustJSON(t *testing.T, s string) []byte {
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
