package console

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"ykgo.local/core/internal/store"
)

// Local demo is a distinct deployment profile, never a fallback login mode.
const demoSchema = "ykgo_demo"
const demoID = "DEMO-001"

func prepareDemo(ctx context.Context, s *store.Stores) error {
	if s.Schema != demoSchema || s.DB == nil {
		return errors.New("demo requires a separate ykgo_demo schema")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// No UID, enrollment, token, transport or real endpoint. Never reassign a row on restart.
	_, err = tx.Exec(ctx, `INSERT INTO devices(id,owner_id,brand,model,version,app,apk,battery,network,online,screen,
 remark,memo,group_name,region,ip,latency)
 VALUES ($1,$2,'虚拟设备','Aurora 01','模拟系统 1.0','桌面','1.0',86,'Wi-Fi',true,true,
 '本地交互演示','点击设备进入模拟控制台。没有连接真实终端。','演示设备','本机','192.0.2.1',0)
 ON CONFLICT (id) DO NOTHING`, demoID, adminID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func mountDemo(mux *http.ServeMux, root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("demo requires an absolute UI directory")
	}
	index := filepath.Join(root, "index.html")
	if f, err := os.Stat(index); err != nil || !f.Mode().IsRegular() {
		return errors.New("build the demo UI first")
	}
	page := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		http.ServeFile(w, r, index)
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /device", page)
	mux.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(root, "favicon.svg")) })
	assets := http.FileServer(http.Dir(filepath.Join(root, "assets")))
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", assets))
	return nil
}

func demoAllowed(pattern string) bool {
	_, route, _ := strings.Cut(pattern, " ")
	switch route {
	case "/auth/login", "/auth/session", "/auth/logout", "/users", "/users/export", "/users/{id}",
		"/devices", "/devices/export", "/devices/{id}", "/devices/groups", "/devices/assign", "/devices/clear-offline":
		return true
	}
	return false
}
