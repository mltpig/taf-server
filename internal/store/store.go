package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

//go:embed schema.sql
var schema string

//go:embed pvp.sql
var pvpSchema string

//go:embed story.sql
var storySchema string

//go:embed jade_rematch.sql
var jadeRematchSchema string

//go:embed roster.sql
var rosterSchema string

//go:embed gifts.json
var gifts []byte

func Open(ctx context.Context, addr, password string) (*sql.DB, error) {
	if password == "" {
		return nil, errors.New("TAF_DB_PASSWORD is required (use make run)")
	}
	if addr == "" {
		addr = "127.0.0.1:13306"
	}
	cfg := mysql.NewConfig()
	cfg.Net, cfg.Addr, cfg.User, cfg.Passwd, cfg.DBName = "tcp", addr, "taf", password, "taf"
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 4*time.Second, 5*time.Second, 5*time.Second
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(24)
	db.SetMaxIdleConns(8)
	db.SetConnMaxLifetime(3 * time.Minute)
	if err := initSchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func initSchema(ctx context.Context, db *sql.DB) error {
	for stmt := range strings.SplitSeq(schema+"\n"+pvpSchema+"\n"+storySchema+"\n"+jadeRematchSchema+"\n"+rosterSchema, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	// Keep any operator edits, including disabled codes, on restart.
	var seed map[string]json.RawMessage
	if err := json.Unmarshal(gifts, &seed); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for code, rewards := range seed {
		if _, err = tx.ExecContext(ctx, "INSERT INTO gift_codes(code,rewards) VALUES(?,?) ON DUPLICATE KEY UPDATE code=code", code, string(rewards)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
