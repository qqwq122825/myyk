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
	Routing       string                       `json:"routing"`
	ObjectBackend string                       `json:"object_backend"`
	S3Endpoint    string                       `json:"s3_endpoint"`
	S3Region      string                       `json:"s3_region"`
	S3Bucket      string                       `json:"s3_bucket"`
	LogEvery      int                          `json:"log_every"`
	Modules       map[string]map[string]string `json:"modules"`
	API           string                       `json:"api"`
	WS            string                       `json:"ws"`
	Worker        string                       `json:"worker"`
	Postgres      string                       `json:"postgres"`
	Redis         string                       `json:"redis"`
	Workers       int                          `json:"workers"`
	Queue         int                          `json:"queue"`
	Mailbox       int                          `json:"mailbox"`
	PingSeconds   int                          `json:"ping_seconds"`
	DrainSeconds  int                          `json:"drain_seconds"`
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
	for k, p := range map[string]*string{
		"ROUTING": &c.Routing, "OBJECT_BACKEND": &c.ObjectBackend,
		"S3_ENDPOINT": &c.S3Endpoint, "S3_REGION": &c.S3Region, "S3_BUCKET": &c.S3Bucket,
		"API": &c.API, "WS": &c.WS, "WORKER": &c.Worker, "POSTGRES": &c.Postgres, "REDIS": &c.Redis} {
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
	switch c.Routing {
	case "", "local":
	case "redis":
		if c.Redis == "" {
			return c, errors.New("routing=redis requires YK_REDIS")
		}
	default:
		return c, errors.New("routing must be local or redis")
	}
	switch c.ObjectBackend {
	case "":
	case "pg":
		if c.Postgres == "" {
			return c, errors.New("object_backend=pg requires YK_POSTGRES")
		}
	case "s3":
		if c.S3Region == "" || c.S3Bucket == "" {
			return c, errors.New("object_backend=s3 requires YK_S3_REGION and YK_S3_BUCKET")
		}
	default:
		return c, errors.New("object_backend must be pg or s3")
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
