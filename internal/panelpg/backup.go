package panelpg

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Dump sends a custom-format dump to stdout. Never put a DSN in argv or logs.
func Dump(path string) error {
	d, err := Load(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pgpass-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	esc := strings.NewReplacer("\\", "\\\\", ":", "\\:")
	_, err = f.WriteString("*:*:*:*:" + esc.Replace(d.Password) + "\n")
	if f.Close() != nil || err != nil {
		return errors.New("cannot prepare backup")
	}
	cmd := exec.Command("pg_dump", "-Fc", "--no-password")
	cmd.Stdout = os.Stdout
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PGHOST=" + d.Host, "PGPORT=" + d.Port, "PGUSER=" + d.User, "PGDATABASE=" + d.Database, "PGSSLMODE=" + d.SSLMode(), "PGPASSFILE=" + f.Name(), "PGCONNECT_TIMEOUT=5"}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Env = append(cmd.Env, "HOME="+home)
	}
	if err = cmd.Run(); err != nil {
		return errors.New("PostgreSQL backup failed; check pg_dump version and grants")
	}
	return nil
}
