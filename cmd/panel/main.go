// One binary/process/port for BaoTa Go projects; no systemd/bootstrap needed.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"ykgo.local/core/internal/app"
	"ykgo.local/core/internal/console"
	_ "ykgo.local/core/internal/module/echo"
	_ "ykgo.local/core/internal/module/moying"
	"ykgo.local/core/internal/panelui"
	"ykgo.local/core/internal/store"
)

var defaultDataDir string // Build-time absolute project data path, no secret.

type setup struct{}

func (setup) Ready(ctx context.Context, s *store.Stores) error {
	return (console.Console{}).Ready(ctx, s)
}
func (setup) Setup(action string, mux *http.ServeMux, s *store.Stores) error {
	if err := (console.Console{}).Setup(action, mux, s); err != nil {
		return err
	}
	if action == "" || action == "panel-install" {
		panelui.Mount(mux, action == "panel-install")
	}
	return nil
}

func configure(origin, listen, data string) error {
	u, err := url.Parse(origin)
	if err != nil || origin != u.Scheme+"://"+u.Host || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) {
		return fmt.Errorf("set -origin to the project's HTTPS origin (HTTP only for loopback testing)")
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("listen must be a numeric loopback address:port; let the panel map the domain")
	}
	data, err = filepath.Abs(data)
	if err != nil || data == string(filepath.Separator) {
		return fmt.Errorf("invalid private data directory")
	}
	for _, p := range []string{data, filepath.Join(data, "objects")} {
		if st, e := os.Lstat(p); e == nil {
			if !st.IsDir() || st.Mode().Perm() != 0700 {
				return fmt.Errorf("data directory must be private 0700: %s", p)
			}
		} else if !os.IsNotExist(e) {
			return e
		} else if e = os.MkdirAll(p, 0700); e != nil {
			return e
		}
	}
	for k, v := range map[string]string{"YK_API": listen, "YK_PG_FILE": filepath.Join(data, "database.json"), "YK_INSTALL_DIR": data, "YK_INSTALL_ORIGIN": origin, "YK_INSTALL_ACCESS": "standalone", "YK_ORIGINS": origin, "YK_SCHEMA": "ykgo", "YK_OBJECT_ROOT": filepath.Join(data, "objects"), "YK_SECURE_COOKIES": fmt.Sprint(u.Scheme == "https")} {
		if err = os.Setenv(k, v); err != nil {
			return err
		}
	}
	for _, k := range []string{"YK_CONFIG", "YK_POSTGRES", "YK_DEMO_UI", "YK_ROUTING", "YK_OBJECT_BACKEND"} {
		os.Unsetenv(k)
	}
	if os.Getenv("YK_REDIS") == "" {
		os.Setenv("YK_REDIS", "redis://127.0.0.1:6379/0")
	}
	// Explicit empty prefix preserves sessions when migrating the existing site.
	if _, configured := os.LookupEnv("YK_COOKIE_PREFIX"); !configured {
		os.Setenv("YK_COOKIE_PREFIX", "ykgo_panel_")
	}
	return nil
}

// Raise only this process's soft FD limit, never the host's hard/global limits.
func prepareFileLimit() (uint64, error) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		return 0, err
	}
	want := min(limit.Max, uint64(65535))
	if limit.Cur < want {
		limit.Cur = want
		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
			return 0, err
		}
	}
	return limit.Cur, nil
}

func main() {
	if defaultDataDir == "" {
		defaultDataDir = ".panel"
	}
	flags := flag.NewFlagSet("ykgo", flag.ExitOnError)
	origin := flags.String("origin", os.Getenv("YK_PANEL_ORIGIN"), "HTTPS origin bound in the panel")
	listen := flags.String("listen", "127.0.0.1:9110", "single loopback listener")
	data := flags.String("data", defaultDataDir, "private persistent project data")
	backup := flags.Bool("backup", false, "write a consistent database backup to stdout")
	_ = flags.Parse(os.Args[1:])
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected arguments")
		os.Exit(2)
	}
	if err := panelui.Ready(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := configure(strings.TrimRight(*origin, "/"), *listen, *data); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !*backup {
		lock, err := os.OpenFile(filepath.Join(os.Getenv("YK_INSTALL_DIR"), ".run.lock"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cannot lock private data directory")
			os.Exit(1)
		}
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			fmt.Fprintln(os.Stderr, "this data directory already has a running ykgo project")
			os.Exit(1)
		}
		defer lock.Close()
		files, err := prepareFileLimit()
		if err != nil {
			fmt.Fprintln(os.Stderr, "cannot prepare process file limit:", err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "Process open-file soft limit:", files)
	}
	fmt.Fprintln(os.Stderr, "YKGO single-project mode: UI/API/WS/Worker on", *listen, "; first setup at", *origin+"/install")
	fmt.Fprintln(os.Stderr, "Installation access file is in the private project data directory; view it in the panel file manager. No default admin/password.")
	// The common runtime owns signal handling and gracefully drains WS/jobs.
	flag.CommandLine = flag.NewFlagSet("runtime", flag.ExitOnError)
	os.Args = []string{os.Args[0]}
	if *backup {
		os.Args = append(os.Args, "pg-backup")
	}
	app.Main("panel", setup{})
}
