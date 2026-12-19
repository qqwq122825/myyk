package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	LogEvery     int                          `json:"log_every"`
	Modules      map[string]map[string]string `json:"modules"`
	API          string                       `json:"api"`
	WS           string                       `json:"ws"`
	Worker       string                       `json:"worker"`
	Postgres     string                       `json:"postgres"`
	Redis        string                       `json:"redis"`
	Workers      int                          `json:"workers"`
	Queue        int                          `json:"queue"`
	Mailbox      int                          `json:"mailbox"`
	PingSeconds  int                          `json:"ping_seconds"`
	DrainSeconds int                          `json:"drain_seconds"`
}

func Load(path string) (Config, error) {
	c := Config{LogEvery: 100, API: "127.0.0.1:9101", WS: "127.0.0.1:9102", Worker: "127.0.0.1:9103", Workers: 4, Queue: 256, Mailbox: 8, PingSeconds: 15, DrainSeconds: 10}
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return c, err
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		if err = dec.Decode(&c); err != nil {
			return c, err
		}
		if dec.Decode(new(any)) != io.EOF {
			return c, errors.New("invalid trailing config")
		}
	}
	for k, p := range map[string]*string{"API": &c.API, "WS": &c.WS, "WORKER": &c.Worker, "POSTGRES": &c.Postgres, "REDIS": &c.Redis} {
		if v, ok := os.LookupEnv("YK_" + k); ok {
			*p = v
		}
	}
	for k, p := range map[string]*int{"LOG_EVERY": &c.LogEvery, "WORKERS": &c.Workers, "QUEUE": &c.Queue, "MAILBOX": &c.Mailbox, "PING_SECONDS": &c.PingSeconds, "DRAIN_SECONDS": &c.DrainSeconds} {
		if v, ok := os.LookupEnv("YK_" + k); ok {
			n, err := strconv.Atoi(v)
			if err != nil {
				return c, fmt.Errorf("invalid YK_%s", k)
			}
			*p = n
		}
		if *p < 1 || *p > 65536 {
			return c, fmt.Errorf("out of range YK_%s", k)
		}
	}
	if c.Workers > 1024 || c.Mailbox > 1024 {
		return c, errors.New("excessive concurrency or mailbox")
	}
	for _, addr := range append([]string{c.API, c.Worker}, strings.Split(c.WS, ",")...) {
		host, port, err := net.SplitHostPort(addr)
		n, e := strconv.Atoi(port)
		if err != nil || e != nil || !net.ParseIP(host).IsLoopback() || n < 1 || n > 65535 {
			return c, errors.New("expected numeric loopback address:port")
		}
	}
	return c, nil
}

func (c Config) Ping() time.Duration  { return time.Duration(c.PingSeconds) * time.Second }
func (c Config) Drain() time.Duration { return time.Duration(c.DrainSeconds) * time.Second }
