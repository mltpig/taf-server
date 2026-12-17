package app

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func randomHex(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func digest(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func (a *api) login(r request) (object, error) {
	var in struct {
		GuestKey string `json:"guestKey"`
	}
	if json.Unmarshal(r.body, &in) != nil {
		return nil, invalid
	}
	tx, err := a.db.BeginTx(r, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var uid string
	if in.GuestKey == "" {
		uid = randomHex(16)
		in.GuestKey = randomHex(32)
		_, err = tx.ExecContext(r, "INSERT INTO players(uid,guest_hash) VALUES(?,?)", uid, digest(in.GuestKey))
	} else {
		err = tx.QueryRowContext(r, "SELECT uid FROM players WHERE guest_hash=?", digest(in.GuestKey)).Scan(&uid)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, unauthorized
		}
	}
	if err != nil {
		return nil, err
	}
	// Bound stale sessions without a separate cleanup process.
	if _, err = tx.ExecContext(r, "DELETE FROM sessions WHERE uid=? AND expires_ms<=?", uid, r.now.UnixMilli()); err != nil {
		return nil, err
	}
	token := randomHex(32)
	expires := r.now.Add(7 * 24 * time.Hour).UnixMilli()
	if _, err = tx.ExecContext(r, "INSERT INTO sessions(token_hash,uid,expires_ms) VALUES(?,?,?)", digest(token), uid, expires); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return object{"uid": uid, "guestKey": in.GuestKey, "token": token, "expiresAt": expires}, nil
}

func (a *api) authenticate(r *request, header string) (string, error) {
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || len(token) != 64 {
		return "", unauthorized
	}
	var uid string
	err := a.db.QueryRowContext(r, "SELECT uid,expires_ms FROM sessions WHERE token_hash=? AND expires_ms>?", digest(token), r.now.UnixMilli()).Scan(&uid, &r.expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", unauthorized
	}
	return uid, err
}
