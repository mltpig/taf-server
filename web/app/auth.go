package app

import (
	"bytes"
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

// A login is exactly {}, {"guestKey":"..."} or {"account":"..."}. Reading
// tokens avoids encoding/json's duplicate-key and case-insensitive fallbacks.
func (a *api) loginFields(body []byte) (name, guestKey string, err error) {
	d := json.NewDecoder(bytes.NewReader(body))
	if tok, e := d.Token(); e != nil || tok != json.Delim('{') {
		return "", "", invalid
	}
	if d.More() {
		key, e := d.Token()
		if e != nil {
			return "", "", invalid
		}
		var value string
		if d.Decode(&value) != nil || value == "" || d.More() {
			return "", "", invalid
		}
		switch key {
		case "account":
			var ok bool
			if name, ok = a.accounts.Normalize(value); !ok {
				return "", "", invalid
			}
		case "guestKey":
			guestKey = value
		default:
			return "", "", invalid
		}
	}
	if tok, e := d.Token(); e != nil || tok != json.Delim('}') || d.InputOffset() != int64(len(bytes.TrimRight(body, " \t\n\r"))) {
		return "", "", invalid
	}
	return name, guestKey, nil
}

// The unique account key serializes concurrent first logins before allocating
// a player. Both the reservation and the session commit in the same transaction.
func namedPlayer(r request, tx *sql.Tx, name string) (string, error) {
	key := digest(name)
	if _, err := tx.ExecContext(r, `INSERT INTO named_accounts(account_hash) VALUES(?)
		ON DUPLICATE KEY UPDATE account_hash=account_hash`, key); err != nil {
		return "", err
	}
	var owner sql.NullString
	if err := tx.QueryRowContext(r, "SELECT uid FROM named_accounts WHERE account_hash=? FOR UPDATE", key).Scan(&owner); err != nil {
		return "", err
	}
	if owner.Valid {
		return owner.String, nil
	}
	uid := randomHex(16)
	// Existing players require a unique guest_hash. Never derive it from
	// the login name, publish it, or allow it through the guest lookup.
	if _, err := tx.ExecContext(r, "INSERT INTO players(uid,guest_hash) VALUES(?,?)", uid, digest(randomHex(32))); err != nil {
		return "", err
	}
	_, err := tx.ExecContext(r, "UPDATE named_accounts SET uid=? WHERE account_hash=?", uid, key)
	return uid, err
}

func (a *api) login(r request) (object, error) {
	name, guestKey, err := a.loginFields(r.body)
	if err != nil {
		return nil, err
	}
	tx, err := a.db.BeginTx(r, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var uid string
	switch {
	case name != "":
		uid, err = namedPlayer(r, tx, name)
	case guestKey == "":
		uid = randomHex(16)
		guestKey = randomHex(32)
		_, err = tx.ExecContext(r, "INSERT INTO players(uid,guest_hash) VALUES(?,?)", uid, digest(guestKey))
	default:
		err = tx.QueryRowContext(r, `SELECT p.uid FROM players p LEFT JOIN named_accounts n ON n.uid=p.uid
			WHERE p.guest_hash=? AND n.uid IS NULL`, digest(guestKey)).Scan(&uid)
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
	result := object{"uid": uid, "token": token, "expiresAt": expires}
	if name != "" {
		result["account"] = name
	} else {
		result["guestKey"] = guestKey
	}
	return result, nil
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
