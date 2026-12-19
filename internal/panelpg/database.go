// Package panelpg stores the application connection to a user-created database.
// It never creates databases or roles. The file is outside the Git checkout.
package panelpg

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Database struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
}

var name = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}$`)
var invalid = errors.New("invalid private PostgreSQL configuration")

func (d Database) SSLMode() string {
	if net.ParseIP(d.Host).IsLoopback() {
		return "disable"
	}
	return "verify-full"
}

func (d Database) Validate() error {
	port, err := strconv.Atoi(d.Port)
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != d.Port ||
		!name.MatchString(d.User) || !name.MatchString(d.Database) || d.Password == "" ||
		len(d.Password) > 1024 || strings.ContainsAny(d.Password, "\x00\r\n") ||
		strings.ContainsAny(d.Host, " /@?#%\\\r\n\t") || d.Host == "" {
		return invalid
	}
	switch strings.ToLower(d.Database) {
	case "postgres", "template0", "template1":
		return invalid
	}
	// Never use the public installer as an arbitrary network client.
	endpoints := os.Getenv("YK_PG_ENDPOINTS")
	if endpoints == "" {
		endpoints = "127.0.0.1:5432"
	}
	for _, ep := range strings.Split(endpoints, ",") {
		if strings.TrimSpace(ep) == net.JoinHostPort(d.Host, d.Port) {
			return nil
		}
	}
	return errors.New("database endpoint not allowed")
}

func (d Database) DSN() string {
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(d.Host, d.Port), User: url.UserPassword(d.User, d.Password), Path: "/" + d.Database, RawQuery: "sslmode=" + d.SSLMode()}
	return u.String()
}

func PrivateDir(path string) bool {
	info, err := os.Lstat(filepath.Dir(path))
	return filepath.IsAbs(path) && err == nil && info.IsDir() && info.Mode().Perm()&0077 == 0
}

func Load(path string) (Database, error) {
	var d Database
	if !PrivateDir(path) {
		return d, invalid
	}
	info, err := os.Lstat(path)
	if err != nil {
		return d, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16384 || info.Mode().Perm()&0077 != 0 {
		return d, invalid
	}
	body, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(body, &d) != nil || d.Validate() != nil {
		return Database{}, invalid
	}
	return d, nil
}

// Stage before migration. Link only a complete, fsynced file, never replace a
// working connection on repeated requests.
func (d Database) Stage(path string) (string, error) {
	if !PrivateDir(path) || d.Validate() != nil {
		return "", invalid
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".database-*")
	if err != nil {
		return "", err
	}
	err = json.NewEncoder(f).Encode(d)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		os.Remove(f.Name())
		return "", invalid
	}
	return f.Name(), nil
}
