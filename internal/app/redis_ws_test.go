package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	"ykgo.local/core/internal/conn"
	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/routing"
	"ykgo.local/core/internal/store"
)

// Only the test binary mounts this synthetic Echo fixture. Two OS processes
// share no Go state; all messages and confirmations must cross Redis.
type echoNode struct {
	module.Module
	role   string
	router *routing.Router
}

func (n *echoNode) Name() string             { return "fixture" }
func (n *echoNode) Init(d module.Deps) error { n.router = d.Routing; return nil }
func (n *echoNode) WebSockets(ws module.WS) {
	ws.Upgrade("/test", module.WSConfig{MaxFrameBytes: 65536}, module.WSHooks{
		OnConnect: func(c module.Conn) {
			if n.role != "A" {
				return
			}
			go func() {
				owner, err := n.router.Bind(c.Context(), "sample", time.Second, func(_ context.Context, b []byte) error { return c.SendBinary(b) })
				if err != nil {
					_ = c.Close(1011, "bind")
					return
				}
				_ = c.SendBinary([]byte("ready"))
				<-c.Done()
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_ = n.router.Unbind(ctx, "sample", owner)
			}()
		},
		OnBinary: func(c module.Conn, p []byte) {
			if n.role != "B" {
				return
			}
			data := bytes.Clone(p)
			go func() {
				err := n.router.Send(c.Context(), "sample", data)
				status := "accepted"
				if errors.Is(err, routing.ErrOffline) {
					status = "offline"
				} else if err != nil {
					status = "error"
				}
				_ = c.SendBinary([]byte(status))
			}()
		},
	})
}

func serveEchoNode(t *testing.T, role string) {
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: os.Getenv("YK_TEST_REDIS_SOCKET"), MaxRetries: -1, ContextTimeoutEnabled: true})
	defer client.Close()
	metrics := platform.NewMetrics()
	mods := []module.Module{&echoNode{role: role}}
	var links transports
	defer links.Close()
	cfg := platform.Config{Routing: "redis"}
	if err := links.initModules(t.Context(), mods, cfg, &store.Stores{Cache: client, Schema: os.Getenv("YK_FIXTURE_SCOPE")}, metrics); err != nil {
		t.Fatal(err)
	}
	hub, err := conn.New(mods, metrics, 4, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err = hub.Mount(mux, mods); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fmt.Println("READY ws" + strings.TrimPrefix(srv.URL, "http") + "/test")
	_, _ = io.Copy(io.Discard, os.Stdin)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = hub.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}
func startEchoNode(t *testing.T, role, scope string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRedisWS$")
	cmd.Env = append(os.Environ(), "YK_ECHO_NODE="+role, "YK_FIXTURE_SCOPE="+scope)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err = cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer cancel()
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("node %s: %v %s", role, err, log.String())
		}
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "READY ws://127.0.0.1:") {
		t.Fatal("start", role, line, err)
	}
	c, _, err := websocket.DefaultDialer.Dial(strings.TrimSpace(strings.TrimPrefix(line, "READY ")), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
	return c
}
func TestRedisWS(t *testing.T) {
	if os.Getenv("YK_TEST_REDIS_SOCKET") == "" {
		t.Skip("run scripts/verify-transports.py")
	}
	if role := os.Getenv("YK_ECHO_NODE"); role != "" {
		serveEchoNode(t, role)
		return
	}
	scope := uuid.NewString()
	a := startEchoNode(t, "A", scope)
	b := startEchoNode(t, "B", scope)
	read := func(c *websocket.Conn) []byte {
		op, data, err := c.ReadMessage()
		if err != nil || op != websocket.BinaryMessage {
			t.Fatal(op, err)
		}
		return data
	}
	if string(read(a)) != "ready" {
		t.Fatal("receiver not ready")
	}
	msg := bytes.Repeat([]byte{0, 0xff, 1, 2}, 16384)
	if err := b.WriteMessage(websocket.BinaryMessage, msg); err != nil {
		t.Fatal(err)
	}
	if string(read(b)) != "accepted" || !bytes.Equal(read(a), msg) {
		t.Fatal("relay mismatch")
	}
	a.Close()
	for deadline := time.Now().Add(3 * time.Second); ; {
		if err := b.WriteMessage(websocket.BinaryMessage, []byte("probe")); err != nil {
			t.Fatal(err)
		}
		if string(read(b)) == "offline" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expected offline")
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Log("two independent WS processes: B -> Redis -> A, 65536 bytes verified; offline after disconnect")
}
