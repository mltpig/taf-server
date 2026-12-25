package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"taf-server/internal/jade"

	"github.com/redis/go-redis/v9"
)

// Mutations and request receipts share the player lock and MySQL transaction.
// Publish cache fills only after commit. A late fill cannot authorize a stale
// read: the expected digest always comes from the locked snapshot.
type jadeTx struct {
	request
	*sql.Tx
	cache   *redis.Client
	writes  map[string][]byte
	profile *jade.Ledger
}

func (a *api) withJade(r request, fn func(*jadeTx) (object, error)) (object, error) {
	j := &jadeTx{request: r, writes: make(map[string][]byte)}
	if a.chat != nil {
		j.cache = a.chat.cache
	}
	data, err := a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		j.Tx = tx
		raw, err := j.snapshot("")
		switch {
		case errors.Is(err, sql.ErrNoRows):
			j.profile = a.jade.Fresh()
			if err = j.save(); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		default:
			j.profile = new(jade.Ledger)
			if err = json.Unmarshal(raw, j.profile); err != nil {
				return nil, err
			}
		}
		if j.profile.Next < 1 || j.profile.Bag == nil || j.profile.Plans == nil || j.profile.Best == nil {
			return nil, errors.New("invalid jade snapshot")
		}
		if err := a.jade.CheckItems(j.profile.Bag); err != nil {
			return nil, err
		}
		return fn(j)
	})
	if err == nil && j.cache != nil && len(j.writes) > 0 {
		ctx, cancel := context.WithTimeout(r, 150*time.Millisecond)
		defer cancel()
		_, e := j.cache.Pipelined(ctx, func(p redis.Pipeliner) error {
			for key, value := range j.writes {
				p.Set(ctx, key, value, 30*time.Minute)
			}
			return nil
		})
		if e != nil {
			log.Printf("jade cache fill: %v", e)
		}
	}
	return data, err
}

func (j *jadeTx) key(id string) string {
	prefix := "taf:jade:" + j.uid + ":"
	if id == "" {
		return prefix + "profile"
	}
	return prefix + "battle:" + id
}

func (j *jadeTx) snapshot(id string) ([]byte, error) {
	var hash, raw []byte
	meta, body := "SELECT snapshot_hash FROM jade_profiles WHERE uid=?", "SELECT snapshot FROM jade_profiles WHERE uid=?"
	args := []any{j.uid}
	if id != "" {
		meta, body = "SELECT timeline_hash FROM jade_battles WHERE uid=? AND battle_id=?", "SELECT UNCOMPRESS(timeline) FROM jade_battles WHERE uid=? AND battle_id=?"
		args = append(args, id)
	}
	key := j.key(id)
	if j.cache != nil {
		if err := j.QueryRowContext(j, meta, args...).Scan(&hash); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(j, 100*time.Millisecond)
		cached, err := j.cache.Get(ctx, key).Bytes()
		cancel()
		if err == nil && bytes.Equal(hash, digest(string(cached))) {
			return cached, nil
		}
	}
	if err := j.QueryRowContext(j, body, args...).Scan(&raw); err != nil {
		return nil, err
	}
	j.writes[key] = raw
	return raw, nil
}

func (j *jadeTx) save() error {
	raw, err := json.Marshal(j.profile)
	if err != nil {
		return err
	}
	j.writes[j.key("")] = raw
	_, err = j.ExecContext(j, `INSERT INTO jade_profiles(uid,snapshot,snapshot_hash) VALUES(?,?,?) AS new
 ON DUPLICATE KEY UPDATE snapshot=new.snapshot,snapshot_hash=new.snapshot_hash`, j.uid, raw, digest(string(raw)))
	return err
}

func (j *jadeTx) receipt(key string, input any) (string, bool, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return "", false, err
	}
	sum := digest(string(raw))
	var prev []byte
	var id sql.NullString
	err = j.QueryRowContext(j, "SELECT input_hash,battle_id FROM jade_requests WHERE uid=? AND request_id=?", j.uid, key).Scan(&prev, &id)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = j.ExecContext(j, "INSERT INTO jade_requests(uid,request_id,input_hash) VALUES(?,?,?)", j.uid, key, sum)
		return "", false, err
	}
	if err != nil {
		return "", false, err
	}
	if !bytes.Equal(sum, prev) {
		return "", false, problem{409, "请求编号已用于其他操作"}
	}
	return id.String, true, nil
}

func (j *jadeTx) active() (string, error) {
	var id string
	err := j.QueryRowContext(j, "SELECT battle_id FROM jade_battles WHERE uid=? AND active=1", j.uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}
