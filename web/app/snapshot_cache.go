package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// A transaction only queues fills. Its caller cannot publish a tentative
// reward, reveal or order, even if the process exits during commit.
type snapshotCache struct {
	client      *redis.Client
	writes      map[string][]byte
	unavailable bool
}

func (c *snapshotCache) put(key string, raw []byte) {
	c.writes[key] = raw // nil invalidates the snapshot
}

// The hash must come from the transaction's locked MySQL state. A delayed
// fill, eviction or corruption can cost a read, never roll back a player.
func (c *snapshotCache) get(ctx context.Context, key string, hash []byte) ([]byte, bool) {
	if raw, ok := c.writes[key]; ok {
		return raw, raw != nil && bytes.Equal(hash, digest(string(raw)))
	}
	if c.client == nil || c.unavailable {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		c.unavailable = err != redis.Nil
		return nil, false
	}
	return raw, bytes.Equal(hash, digest(string(raw)))
}

// Call only while the row is protected by a player or session lock.
// Query meta for the authoritative digest and body for the exact bytes.
func (c *snapshotCache) readSnapshot(ctx context.Context, tx *sql.Tx, key, meta, body string, args ...any) ([]byte, error) {
	var hash, raw []byte
	if c.client != nil {
		if err := tx.QueryRowContext(ctx, meta, args...).Scan(&hash); err != nil {
			return nil, err
		}
		if cached, ok := c.get(ctx, key, hash); ok {
			return cached, nil
		}
	}
	if err := tx.QueryRowContext(ctx, body, args...).Scan(&raw); err != nil {
		return nil, err
	}
	if c.client != nil && !bytes.Equal(hash, digest(string(raw))) {
		return nil, errors.New("invalid SQL snapshot digest")
	}
	c.put(key, raw)
	return raw, nil
}

func (a *api) withSnapshots(r request, fn func(*sql.Tx, *snapshotCache) (object, error)) (object, error) {
	c := &snapshotCache{writes: make(map[string][]byte)}
	if a.chat != nil {
		c.client = a.chat.cache
	}
	var keys []string
	data, err := a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		result, err := fn(tx, c)
		if err != nil || c.client == nil {
			return result, err
		}
		keys = slices.Sorted(maps.Keys(c.writes))
		for _, key := range keys {
			_, err := tx.ExecContext(r, `INSERT INTO snapshot_outbox(cache_key,payload) VALUES(?,COMPRESS(?)) AS new
				ON DUPLICATE KEY UPDATE payload=new.payload`, key, c.writes[key])
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	})
	if err == nil && len(keys) > 0 && !c.unavailable {
		// SQL has committed. A cache failure must not turn a successful
		// command into an ambiguous failure at the HTTP boundary.
		if _, e := publishSnapshots(r, a.db, c.client, keys); e != nil {
			log.Printf("snapshot publication deferred: %v", e)
		}
	}
	return data, err
}

const snapshotBatch = 16

// A publisher locks only pending keys, never players or battles. Re-read
// the latest pending payload rather than using a caller's possibly stale
// in-memory copy. Holding the lock through Redis SET and acknowledgement
// serializes publishers, even across multiple servers and restarts.
func publishSnapshots(ctx context.Context, db *sql.DB, client *redis.Client, keys []string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	query := "SELECT cache_key,UNCOMPRESS(payload) FROM snapshot_outbox "
	var args []any
	if len(keys) == 0 {
		query += "ORDER BY queued_at LIMIT ?"
		args = append(args, snapshotBatch)
	} else {
		query += "WHERE cache_key IN (" + strings.Repeat("?,", len(keys)-1) + "?)"
		for _, key := range keys {
			args = append(args, key)
		}
	}
	rows, err := tx.QueryContext(ctx, query+" FOR UPDATE SKIP LOCKED", args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	pipe := client.Pipeline()
	var published []any
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return 0, err
		}
		published = append(published, key)
		if raw == nil {
			pipe.Del(ctx, key)
		} else {
			pipe.Set(ctx, key, raw, 30*time.Minute)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(published) == 0 {
		return 0, nil
	}
	if _, err = pipe.Exec(ctx); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM snapshot_outbox WHERE cache_key IN ("+strings.Repeat("?,", len(published)-1)+"?)", published...)
	if err != nil {
		return 0, err
	}
	return len(published), tx.Commit()
}

// RunSnapshotRepair retries any work left by a process exit or Redis outage.
// Repeating a completed SET or DEL after a lost acknowledgement is harmless.
func RunSnapshotRepair(ctx context.Context, db *sql.DB, chat *Chat) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		n, err := publishSnapshots(ctx, db, chat.cache, nil)
		if err != nil && ctx.Err() == nil {
			log.Printf("snapshot repair: %v", err)
		} else if n == snapshotBatch {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
