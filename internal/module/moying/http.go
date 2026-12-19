package moying

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// httpOnline answers /api/client/online: the client stores the returned
// deviceToken and then opens /ws/device. Any non-empty token is accepted
// because the device id is bound by the first register/status frame.
func (m *Moying) httpOnline(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	var p struct {
		DeviceID  string `json:"deviceId"`
		Brand     string `json:"brand"`
		Model     string `json:"model"`
		OsVersion string `json:"osVersion"`
		AppVer    string `json:"appVersion"`
		AppName   string `json:"appName"`
		ApkID     string `json:"apkId"`
		Package   string `json:"packageName"`
	}
	_ = json.Unmarshal(body, &p)
	if p.DeviceID == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "missing deviceId"})
		return
	}
	info := deviceInfo{DeviceID: p.DeviceID, Brand: p.Brand, Model: p.Model, AppName: p.AppName,
		ApkVer: p.AppVer, Apkid: p.ApkID, Pkg: p.Package}
	_ = m.upsertDevice(r.Context(), info, true)
	writeJSON(w, 200, map[string]any{"ok": true, "deviceToken": "moying-" + p.DeviceID})
}

func (m *Moying) httpRegister(w http.ResponseWriter, r *http.Request) {
	m.httpOnline(w, r)
}

func (m *Moying) httpAdv(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"resOk": true, "token": ""})
}

func (m *Moying) httpScreenshot(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(8 << 20); err != nil && err != http.ErrNotMultipart {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad form"})
		return
	}
	device := r.FormValue("deviceId")
	f, _, err := r.FormFile("file")
	if err != nil || device == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "missing file or deviceId"})
		return
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, 8<<20))
	if len(data) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "empty file"})
		return
	}
	m.saveFrame(r.Context(), device, base64.StdEncoding.EncodeToString(data), 0, 0)
	_ = m.upsertDevice(r.Context(), deviceInfo{DeviceID: device}, true)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (m *Moying) httpScreenshotSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "session_id": "", "expires_at": ""})
}

func (m *Moying) httpDeviceLog(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	m.log.Debug("device_log", "body", string(body))
	writeJSON(w, 200, map[string]any{"ok": true})
}
