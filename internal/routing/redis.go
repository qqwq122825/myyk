package routing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var (
	ErrBound       = errors.New("route already claimed")
	ErrUnconfirmed = errors.New("delivery not confirmed")
	ErrRejected    = errors.New("receiver rejected message")
)

const deliveryTimeout = 2 * time.Second
const maxPayload = 1 << 20

// Compare both process identity and binding generation: a delayed cleanup
// must never delete or extend a successor's lease.
const changeLease = `
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
if ARGV[2] == '0' then return redis.call('DEL', KEYS[1]) end
return redis.call('PEXPIRE', KEYS[1], ARGV[2])`

type lease struct {
	owner Owner
	ttl   time.Duration
	next  time.Time
}

type envelope struct {
	ID    string
	From  string
	Owner Owner
	Key   string
	Data  []byte
	Ack   string
}

type redisBus struct {
	client  *redis.Client
	prefix  string
	router  *Router
	sub     *redis.PubSub
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	once    sync.Once
	mu      sync.Mutex
	leases  map[string]lease
	pending map[string]chan envelope
}

var _ Directory = (*redisBus)(nil)
var _ Forwarder = (*redisBus)(nil)

// NewRedis opens a private, process-unique inbox. The caller owns client.
// Close before closing the Redis client. Never silently switch to local mode.
func NewRedis(ctx context.Context, client *redis.Client, scope string) (*Router, func(), error) {
	if client == nil || scope == "" {
		return nil, nil, errors.New("Redis routing requires a client and scope")
	}
	prefix := fmt.Sprintf("yk:route:v1:%d:%s:", client.Options().DB, base64.RawURLEncoding.EncodeToString([]byte(scope)))
	lifetime, cancel := context.WithCancel(ctx)
	b := &redisBus{client: client, prefix: prefix, ctx: lifetime, cancel: cancel, leases: map[string]lease{}, pending: map[string]chan envelope{}}
	b.router = New(uuid.NewString(), b, b)
	boot, done := context.WithTimeout(ctx, 3*time.Second)
	defer done()
	b.sub = client.Subscribe(boot, b.inbox(b.router.instance))
	msg, err := b.sub.ReceiveTimeout(boot, 3*time.Second)
	sub, ok := msg.(*redis.Subscription)
	if err == nil && (!ok || sub.Kind != "subscribe" || sub.Channel != b.inbox(b.router.instance)) {
		err = errors.New("missing subscription confirmation")
	}
	if err != nil {
		cancel()
		_ = b.sub.Close()
		return nil, nil, fmt.Errorf("subscribe routing inbox: %w", err)
	}
	messages := b.sub.Channel(redis.WithChannelSize(64))
	b.wg.Go(func() { b.listen(messages) })
	b.wg.Go(b.renewLoop)
	return b.router, b.close, nil
}

func (b *redisBus) inbox(id string) string { return b.prefix + "in:" + id }
func (b *redisBus) key(k string) string    { return b.prefix + "owner:" + k }
func value(o Owner) string                 { return o.Instance + "/" + o.Generation }
func validKey(k string) bool               { return k != "" && len(k) <= 512 && utf8.ValidString(k) }

func (b *redisBus) Claim(ctx context.Context, k string, o Owner, ttl time.Duration) error {
	if !validKey(k) || ttl < time.Second {
		return errors.New("invalid route key or TTL below one second")
	}
	if b.ctx.Err() != nil {
		return ErrOffline
	}
	ok, err := b.client.SetNX(ctx, b.key(k), value(o), ttl).Result()
	if err != nil {
		return err
	}
	if !ok {
		return ErrBound
	}
	b.mu.Lock()
	if b.ctx.Err() != nil {
		b.mu.Unlock()
		_ = b.Release(ctx, k, o)
		return ErrOffline
	}
	b.leases[k] = lease{o, ttl, time.Now().Add(ttl / 3)}
	b.mu.Unlock()
	return nil
}

func (b *redisBus) Lookup(ctx context.Context, k string) (Owner, error) {
	if !validKey(k) || b.ctx.Err() != nil {
		return Owner{}, ErrOffline
	}
	raw, err := b.client.Get(ctx, b.key(k)).Result()
	if errors.Is(err, redis.Nil) {
		return Owner{}, ErrOffline
	}
	if err != nil {
		return Owner{}, err
	}
	if len(raw) != 73 || raw[36] != '/' || uuid.Validate(raw[:36]) != nil || uuid.Validate(raw[37:]) != nil {
		return Owner{}, ErrOffline
	}
	return Owner{raw[:36], raw[37:]}, nil
}

func (b *redisBus) Renew(ctx context.Context, k string, o Owner, ttl time.Duration) error {
	if ttl < time.Second {
		return errors.New("invalid lease TTL")
	}
	n, err := b.client.Eval(ctx, changeLease, []string{b.key(k)}, value(o), ttl.Milliseconds()).Int()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrOffline
	}
	return nil
}

func (b *redisBus) Release(ctx context.Context, k string, o Owner) error {
	b.mu.Lock()
	if b.leases[k].owner == o {
		delete(b.leases, k)
	}
	b.mu.Unlock()
	return b.client.Eval(ctx, changeLease, []string{b.key(k)}, value(o), 0).Err()
}

func (b *redisBus) renewLoop() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case now := <-t.C:
			b.mu.Lock()
			due := make(map[string]lease)
			for k, l := range b.leases {
				if !l.next.After(now) {
					due[k] = l
				}
			}
			b.mu.Unlock()
			if len(due) == 0 {
				continue
			}
			// One batch rather than one goroutine or one network round trip per binding.
			pipe := b.client.Pipeline()
			cmds := make(map[string]*redis.Cmd, len(due))
			for k, l := range due {
				cmds[k] = pipe.Eval(b.ctx, changeLease, []string{b.key(k)}, value(l.owner), l.ttl.Milliseconds())
			}
			_, _ = pipe.Exec(b.ctx)
			for k, cmd := range cmds {
				n, err := cmd.Int()
				if err != nil {
					continue
				} // retry next tick; expired keys cannot be resurrected
				l := due[k]
				b.mu.Lock()
				if b.leases[k].owner == l.owner {
					if n == 0 {
						delete(b.leases, k)
					} else {
						l.next = now.Add(l.ttl / 3)
						b.leases[k] = l
					}
				}
				b.mu.Unlock()
				if n == 0 {
					b.router.remove(k, l.owner)
				}
			}
		}
	}
}

func (b *redisBus) Forward(ctx context.Context, o Owner, k string, data []byte) error {
	if b.ctx.Err() != nil {
		return ErrOffline
	}
	if len(data) > maxPayload {
		return errors.New("route message exceeds 1 MiB")
	}
	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	msg := envelope{ID: uuid.NewString(), From: b.router.instance, Owner: o, Key: k, Data: data}
	wire, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	reply := make(chan envelope, 1)
	b.mu.Lock()
	b.pending[msg.ID] = reply
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.pending, msg.ID); b.mu.Unlock() }()
	n, err := b.client.Publish(ctx, b.inbox(o.Instance), wire).Result()
	if err != nil {
		return errors.Join(ErrUnconfirmed, err)
	}
	if n == 0 {
		return ErrOffline
	}
	select {
	case result := <-reply:
		if result.From != o.Instance || result.Owner != o {
			return ErrUnconfirmed
		}
		switch result.Ack {
		case "ok":
			return nil
		case "offline":
			return ErrOffline
		default:
			return ErrRejected
		}
	case <-ctx.Done():
		return errors.Join(ErrUnconfirmed, ctx.Err())
	case <-b.ctx.Done():
		return ErrUnconfirmed
	}
}

func (b *redisBus) listen(messages <-chan *redis.Message) {
	defer b.cancel()
	// Keep replies independent of receiver execution, even for reciprocal sends.
	requests := make(chan envelope, 32)
	b.wg.Go(func() {
		for {
			select {
			case <-b.ctx.Done():
				return
			case msg := <-requests:
				b.handle(msg)
			}
		}
	})
	for {
		select {
		case <-b.ctx.Done():
			return
		case m, ok := <-messages:
			if !ok {
				return
			}
			if len(m.Payload) > 2*maxPayload {
				continue
			}
			var e envelope
			if json.Unmarshal([]byte(m.Payload), &e) != nil || uuid.Validate(e.ID) != nil || uuid.Validate(e.From) != nil {
				continue
			}
			if e.Ack != "" {
				b.mu.Lock()
				ch := b.pending[e.ID]
				b.mu.Unlock()
				select {
				case ch <- e:
				default:
				}
				continue
			}
			if e.Owner.Instance != b.router.instance || !validKey(e.Key) || len(e.Data) > maxPayload {
				continue
			}
			select {
			case requests <- e:
			default:
				b.reply(e, "busy")
			}
		}
	}
}

func (b *redisBus) handle(m envelope) {
	ctx, cancel := context.WithTimeout(b.ctx, deliveryTimeout)
	defer cancel()
	status := "rejected"
	defer func() {
		if recover() != nil {
			status = "rejected"
		}
		b.reply(m, status)
	}()
	o, err := b.Lookup(ctx, m.Key)
	if errors.Is(err, ErrOffline) || (err == nil && o != m.Owner) {
		status = "offline"
		return
	}
	if err != nil {
		return
	}
	err = b.router.Deliver(ctx, o, m.Key, m.Data)
	if err == nil {
		status = "ok"
	} else if errors.Is(err, ErrOffline) {
		status = "offline"
	}
}

func (b *redisBus) reply(m envelope, status string) {
	raw, _ := json.Marshal(envelope{ID: m.ID, From: b.router.instance, Owner: m.Owner, Ack: status})
	ctx, cancel := context.WithTimeout(b.ctx, time.Second)
	defer cancel()
	_ = b.client.Publish(ctx, b.inbox(m.From), raw).Err()
}

func (b *redisBus) close() {
	b.once.Do(func() {
		b.cancel()
		_ = b.sub.Close()
		b.wg.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		pipe := b.client.Pipeline()
		b.mu.Lock()
		for k, l := range b.leases {
			b.router.remove(k, l.owner)
			pipe.Eval(ctx, changeLease, []string{b.key(k)}, value(l.owner), 0)
		}
		clear(b.leases)
		b.mu.Unlock()
		_, _ = pipe.Exec(ctx) // TTL bounds cleanup if Redis is unavailable.
	})
}
