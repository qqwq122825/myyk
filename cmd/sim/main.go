// sim is an echo-only, loopback-only closed-loop capacity probe.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

type histogram [20002]atomic.Int64

func (h *histogram) add(d time.Duration) { h[min(int((d+99999)/100000), len(h)-1)].Add(1) }
func (h *histogram) qt(n, p int64) float64 {
	if n == 0 {
		return -1
	}
	var sum int64
	for i := range h {
		sum += h[i].Load()
		if sum*100 >= p*n {
			return float64(i) / 10
		}
	}
	return -1
}

func main() {
	burst := flag.Int("burst", 1, "independent frames per TCP write, 1..8")
	first := flag.Int("source-first", 0, "optional first explicit loopback source port")
	n := flag.Int("n", 100, "connection count")
	q := flag.Int("qps", 1000, "aggregate target")
	span := flag.Duration("duration", 10*time.Second, "sample window")
	ports := flag.String("ports", "9102", "comma-separated local ws ports")
	flag.Parse()
	if *burst < 1 || *burst > 8 || (*first != 0 && (*first < 1024 || *first > 65535-*n)) || *n < 1 || *n > 30000 || *q < 1 || *q > 200000 || *span < time.Second {
		flag.Usage()
		os.Exit(2)
	}
	pp := strings.Split(*ports, ",")
	for _, p := range pp {
		if v, err := strconv.Atoi(p); err != nil || v < 1 || v > 65535 {
			panic("bad port")
		}
	}
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second, ReadBufferSize: 256, WriteBufferSize: 256}
	dialer.NetDialContext = (&net.Dialer{Timeout: 3 * time.Second}).DialContext
	if *first != 0 {
		var next atomic.Int32
		dialer.NetDialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			for {
				port := *first + int(next.Add(1)) - 1
				if port > 65535 {
					return nil, errors.New("no free source ports")
				}
				d := net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}}
				c, e := d.DialContext(ctx, network, address)
				if !errors.Is(e, syscall.EADDRINUSE) && !errors.Is(e, syscall.EADDRNOTAVAIL) {
					return c, e
				}
			}
		}
	}
	var dialing, finished sync.WaitGroup
	gate := make(chan struct{}, 64)
	run := make(chan struct{})
	var begin, end time.Time
	var connected, failed, within, acks, late atomic.Int64
	var latency, schedule histogram
	for i := 0; i < *n; i++ {
		gate <- struct{}{}
		dialing.Add(1)
		finished.Go(func() {
			c, _, err := dialer.Dial("ws://127.0.0.1:"+pp[i%len(pp)]+"/ws", nil)
			<-gate
			if err != nil {
				if failed.Add(1) == 1 {
					fmt.Fprintln(os.Stderr, err)
				}
				dialing.Done()
				return
			}
			defer c.Close()
			c.SetReadLimit(256)
			connected.Add(1)
			dialing.Done()
			<-run
			step := time.Second * time.Duration(*n**burst) / time.Duration(*q)
			when := begin.Add(time.Second * time.Duration(i**burst) / time.Duration(*q))
			data := make([]byte, 32)
			copy(data, "echo\n")
			binary.BigEndian.PutUint64(data[5:], uint64(i))
			packet := make([]byte, 38**burst)
			deadline := end.Add(4 * time.Second)
			c.UnderlyingConn().SetDeadline(deadline)
			// Gorilla leaves its short control-write deadline on the shared socket.
			pong := c.PingHandler()
			c.SetPingHandler(func(payload string) error {
				if err := pong(payload); err != nil {
					return err
				}
				return c.UnderlyingConn().SetWriteDeadline(deadline)
			})
			defer func() { time.Sleep(time.Until(end.Add(time.Second))) }()
			for k := 0; when.Before(end); k++ {
				time.Sleep(time.Until(when))
				start := time.Now()
				if !start.Before(end) {
					break
				}
				// Every independent 32-byte binary frame is masked and numbered.
				for j := range *burst {
					binary.BigEndian.PutUint64(data[13:], uint64(k**burst+j))
					f := packet[j*38 : (j+1)*38]
					f[0] = 0x82
					f[1] = 0x80 | 32
					rand.Read(f[2:6])
					for p, v := range data {
						f[6+p] = v ^ f[2+p%4]
					}
				}
				if _, err = c.UnderlyingConn().Write(packet); err != nil {
					if failed.Add(1) == 1 {
						fmt.Fprintln(os.Stderr, "write", err)
					}
					return
				}
				for j := range *burst {
					binary.BigEndian.PutUint64(data[13:], uint64(k**burst+j))
					op, p, e := c.ReadMessage()
					now := time.Now()
					if e != nil || op != websocket.BinaryMessage || !bytes.Equal(p, data) {
						if failed.Add(1) == 1 {
							fmt.Fprintln(os.Stderr, "read", e)
						}
						return
					}
					if now.Before(end) {
						within.Add(1)
					} else {
						late.Add(1)
					}
					acks.Add(1)
					latency.add(now.Sub(start))
					schedule.add(now.Sub(when))
				}
				when = when.Add(step)
			}
		})
	}
	dialing.Wait()
	fmt.Fprintln(os.Stderr, "connected", connected.Load())
	begin = time.Now().Add(time.Second)
	end = begin.Add(*span)
	close(run)
	finished.Wait()
	count := acks.Load()
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"burst": *burst, "connections": connected.Load(), "errors": failed.Load(), "target": *q, "seconds": span.Seconds(), "total_acks": count, "late_acks": late.Load(), "qps": float64(within.Load()) / span.Seconds(),
		"p50_ms": latency.qt(count, 50), "p95_ms": latency.qt(count, 95), "p99_ms": latency.qt(count, 99), "schedule_p99_ms": schedule.qt(count, 99)})
	if failed.Load() > 0 || count == 0 {
		os.Exit(1)
	}
}
