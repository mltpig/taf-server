package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net"
	"strings"
	"time"

	"taf-server/internal/account"
	"taf-server/internal/jade"
	"taf-server/internal/pvp"

	http "github.com/dobyte/due/component/http/v2"
)

type Config struct {
	Addr, Origins string
	Chat          *Chat
}

type api struct {
	accounts account.Rules
	db       *sql.DB
	chat     *Chat
	jade     *jade.Tables
	pvp      *pvp.Rules
}

func NewServer(db *sql.DB, cfg Config) (*http.Server, error) {
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, err
	}
	cors := http.CorsOptions{Enable: true, AllowMethods: []string{"GET", "POST", "OPTIONS"}, AllowHeaders: []string{"Authorization", "Content-Type"}}
	if cfg.Origins != "" {
		cors.AllowOrigins = strings.Split(cfg.Origins, ",")
	} else if !net.ParseIP(host).IsLoopback() {
		cors.Enable = false
	}
	server := http.NewServer(http.WithName("taf"), http.WithAddr(cfg.Addr), http.WithBodyLimit(16384), http.WithCorsOptions(cors))
	tables, err := jade.LoadGame()
	if err != nil {
		return nil, err
	}
	rules := tables.Five
	accounts, err := account.Load()
	if err != nil {
		return nil, err
	}
	a := &api{db: db, chat: cfg.Chat, jade: tables, pvp: rules, accounts: accounts}
	r := server.Proxy().Router()
	r.Get("/healthz", func(c http.Context) error {
		ctx, cancel := context.WithTimeout(c.Context(), time.Second)
		defer cancel()
		if db.PingContext(ctx) != nil || (a.chat != nil && a.chat.cache.Ping(ctx).Err() != nil) {
			return c.Status(503).JSON(object{"ok": false})
		}
		return c.JSON(object{"ok": true})
	})
	v1 := r.Group("/api/v1")
	v1.Post("/login", a.handle(false, a.login))
	v1.Post("/getServerTime", a.handle(true, serverTime))
	v1.Post("/updateServerRank", a.handle(true, a.updateRank))
	v1.Post("/getServerRank", a.handle(true, a.getRank))
	v1.Post("/getCode", a.handle(true, a.getCode))
	if err := a.registerRoster(v1); err != nil {
		return nil, err
	}
	v1.Post("/formation/preview", a.handle(true, a.formationPreview))
	v1.Post("/jade/profile", a.handle(true, a.jadeProfile))
	v1.Post("/jade/loadout", a.handle(true, a.jadeLoadout))
	if err := validateGuidance(rules); err != nil {
		return nil, err
	}
	for _, op := range []string{"profile", "save", "select", "start", "order", "leave", "ack", "skip"} {
		v1.Post("/story/"+op, a.handle(true, a.storyRoute(op)))
	}
	v1.Post("/jade/action", a.handle(true, a.jadeAction))
	v1.Post("/jade/start", a.handle(true, a.jadeStart))
	v1.Post("/jade/command", a.handle(true, a.jadeCommand))
	v1.Post("/jade/finish", a.handle(true, a.jadeFinish))
	v1.Post("/jade/claim", a.handle(true, a.jadeClaim))
	a.registerJadeRematch(v1)
	if err := a.registerPractice(v1); err != nil {
		return nil, err
	}
	if err := a.registerArena(v1); err != nil {
		return nil, err
	}
	if a.chat != nil {
		v1.Post("/chat/ticket", a.handle(true, a.chat.ticket))
		v1.Post("/chat/history", a.handle(true, a.chat.history))
		v1.Post("/chat/send", a.handle(true, a.sendChat))
		v1.Get("/chat/ws", a.chat.socket(cfg))
	}
	return server, nil
}

type object map[string]any
type request struct {
	context.Context
	uid     string
	expires int64
	body    []byte
	now     time.Time
}
type problem struct {
	status  int
	message string
}

func (p problem) Error() string { return p.message }

var invalid = problem{400, "请求参数不正确"}
var unauthorized = problem{401, "登录凭据无效或已过期"}

func (a *api) handle(auth bool, fn func(request) (object, error)) http.Handler {
	return func(c http.Context) error {
		ctx, cancel := context.WithTimeout(c.Context(), 4*time.Second)
		defer cancel()
		req := request{Context: ctx, body: c.Body(), now: time.Now()}
		var err error
		var data object
		if auth {
			req.uid, err = a.authenticate(&req, c.Get("Authorization"))
		}
		if err == nil {
			if s := strings.TrimSpace(string(req.body)); !strings.HasPrefix(s, "{") || !json.Valid(req.body) {
				err = invalid
			} else {
				data, err = fn(req)
			}
		}
		status := 0
		if err != nil {
			var p problem
			if !errors.As(err, &p) {
				log.Printf("%s: %v", c.Path(), err)
				p = problem{500, "服务暂时不可用，请稍后重试"}
			}
			status = p.status
			c.Status(status)
			data = object{"error": p.message}
		}
		data["time"] = time.Now().UnixMilli()
		return c.JSON(object{"status": status, "data": data})
	}
}

func serverTime(request) (object, error) {
	return object{"ver": "1.1.49", "verNum": 1149, "review": false, "adMode": "free"}, nil
}

// Serialize per-player operations, including retries of gifts and chat messages.
func (a *api) withPlayer(r request, fn func(*sql.Tx) (object, error)) (object, error) {
	tx, err := a.db.BeginTx(r, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var uid string
	if err = tx.QueryRowContext(r, "SELECT uid FROM players WHERE uid=? FOR UPDATE", r.uid).Scan(&uid); err != nil {
		return nil, err
	}
	data, err := fn(tx)
	if err != nil {
		return nil, err
	}
	return data, tx.Commit()
}
