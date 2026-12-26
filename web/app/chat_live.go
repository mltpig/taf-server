package app

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	http "github.com/dobyte/due/component/http/v2"
	"github.com/fasthttp/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/valyala/fasthttp"
)

// One Redis subscription and one ordered DB cursor per process, not per socket.
type Chat struct {
	db      *sql.DB
	cache   *redis.Client
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	mu      sync.Mutex
	clients map[chan message]struct{}
}

func OpenChat(ctx context.Context, db *sql.DB, addr, password string) (*Chat, error) {
	if addr == "" {
		addr = "127.0.0.1:16379"
	}
	if password == "" {
		return nil, errors.New("TAF_REDIS_PASSWORD is required (use make run)")
	}
	cache := redis.NewClient(&redis.Options{Addr: addr, Password: password, DialTimeout: time.Second, DialerRetries: 1, ReadTimeout: time.Second, WriteTimeout: time.Second, ContextTimeoutEnabled: true, MaxRetries: -1})
	h := &Chat{db: db, cache: cache, clients: make(map[chan message]struct{}), done: make(chan struct{})}
	id, err := h.head(ctx)
	if err != nil {
		cache.Close()
		return nil, err
	}
	sub := cache.Subscribe(ctx, chatChannel)
	if _, err = sub.ReceiveTimeout(ctx, 3*time.Second); err != nil {
		// go-redis retries the subscription when the network returns. A
		// cache outage must not block MySQL-backed game sessions on boot.
		var serverErr redis.Error
		if errors.As(err, &serverErr) || ctx.Err() != nil {
			sub.Close()
			cache.Close()
			return nil, err
		}
		log.Printf("Redis unavailable at startup, using MySQL until recovery: %v", err)
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	go h.listen(sub, id)
	return h, nil
}

func (h *Chat) Close() {
	h.cancel()
	<-h.done
	h.cache.Close()
}

func (h *Chat) listen(sub *redis.PubSub, cursor int64) {
	defer close(h.done)
	defer sub.Close()
	notifications := sub.Channel()
	repair := time.NewTicker(3 * time.Second)
	defer repair.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case _, ok := <-notifications:
			if !ok {
				notifications = nil
			}
		case <-repair.C:
		}
		for {
			ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
			list, err := h.queryMessages(ctx, "WHERE id>? ORDER BY id LIMIT 100", cursor)
			cancel()
			if err != nil {
				if h.ctx.Err() == nil {
					log.Printf("chat catch-up: %v", err)
				}
				break
			}
			h.mu.Lock()
			for _, m := range list {
				for ch := range h.clients {
					select {
					case ch <- m:
					default:
						// Slow clients reconnect with a fresh history snapshot.
						delete(h.clients, ch)
						close(ch)
					}
				}
				cursor = m.ID
			}
			h.mu.Unlock()
			if len(list) < 100 {
				break
			}
		}
	}
}

func (h *Chat) ticket(r request) (object, error) {
	token := randomHex(32)
	if err := h.cache.Set(r, chatPrefix+"ticket:"+token, r.expires, time.Second*30).Err(); err != nil {
		return nil, chatUnavailable
	}
	return object{"ticket": token}, nil
}

func (h *Chat) socket(cfg Config) http.Handler {
	host, _, _ := net.SplitHostPort(cfg.Addr)
	allowed := strings.Split(cfg.Origins, ",")
	upgrader := websocket.FastHTTPUpgrader{CheckOrigin: func(c *fasthttp.RequestCtx) bool {
		origin := string(c.Request.Header.Peek("Origin"))
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
			return false
		}
		if strings.EqualFold(u.Host, string(c.Host())) {
			return true
		}
		if cfg.Origins != "" {
			return slices.Contains(allowed, origin)
		}
		return net.ParseIP(host).IsLoopback() && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
	}}
	return func(c http.Context) error {
		if !websocket.FastHTTPIsWebSocketUpgrade(c.RequestCtx()) {
			return c.SendStatus(426)
		}
		if !upgrader.CheckOrigin(c.RequestCtx()) {
			return c.SendStatus(403)
		}
		token := c.Query("ticket")
		if len(token) != 64 {
			return c.SendStatus(401)
		}
		expires, err := h.cache.GetDel(c.Context(), chatPrefix+"ticket:"+token).Int64()
		if errors.Is(err, redis.Nil) {
			return c.SendStatus(401)
		}
		if err != nil {
			return c.SendStatus(503)
		}
		if expires <= time.Now().UnixMilli() {
			return c.SendStatus(401)
		}
		return upgrader.Upgrade(c.RequestCtx(), func(conn *websocket.Conn) { h.serve(conn, time.UnixMilli(expires)) })
	}
}

func (h *Chat) serve(conn *websocket.Conn, expires time.Time) {
	// Register before querying history. Skip queued IDs already in the snapshot.
	queue := make(chan message, 128)
	h.mu.Lock()
	h.clients[queue] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, queue)
		h.mu.Unlock()
	}()

	disconnected := make(chan struct{})
	conn.SetReadLimit(512)
	var pong atomic.Int64
	pong.Store(time.Now().Unix())
	conn.SetPongHandler(func(string) error {
		pong.Store(time.Now().Unix())
		return nil
	})
	go func() {
		defer close(disconnected)
		// Receive close and pong control frames. All application writes use HTTP.
		_, _, _ = conn.ReadMessage()
	}()
	defer func() {
		// fasthttp closes its hijacked connection only after this handler returns.
		// Unblock the reader before returning the buffers to its pool.
		conn.NetConn().SetDeadline(time.Now())
		<-disconnected
	}()
	write := func(frame object) error {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(frame)
	}
	ctx, cancel := context.WithTimeout(h.ctx, 4*time.Second)
	p, err := h.page(ctx, 0, pageSize)
	cancel()
	if err != nil || !time.Now().Before(expires) {
		return
	}
	if write(object{"type": "history", "list": p.List, "hasMore": p.HasMore}) != nil {
		return
	}
	var last int64
	if n := len(p.List); n > 0 {
		last = p.List[n-1].ID
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	timeout := time.NewTimer(time.Until(expires))
	defer timeout.Stop()
	for {
		select {
		case <-disconnected:
			return
		case <-h.ctx.Done():
			return
		case <-timeout.C:
			return
		case <-ping.C:
			if time.Now().Unix()-pong.Load() > 60 || conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		case m, ok := <-queue:
			if !ok {
				return
			}
			if m.ID > last {
				if write(object{"type": "message", "message": m}) != nil {
					return
				}
				last = m.ID
			}
		}
	}
}
