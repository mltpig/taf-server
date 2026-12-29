package app

import (
	"database/sql"
	"encoding/json"
	"errors"

	"taf-server/internal/roster"
)

// Call under the player's existing transaction lock. Only the roster ledger
// determines ownership. A missing ledger starts with the configured party.
func (a *api) rosterFor(r request, tx *sql.Tx) (*roster.Profile, error) {
	var raw []byte
	err := tx.QueryRowContext(r, "SELECT snapshot FROM roster_profiles WHERE uid=?", r.uid).Scan(&raw)
	var p *roster.Profile
	switch {
	case errors.Is(err, sql.ErrNoRows):
		p = roster.New()
	case err != nil:
		return nil, err
	default:
		p = new(roster.Profile)
		if err = json.Unmarshal(raw, p); err != nil {
			return nil, err
		}
		if err = p.Restore(); err != nil {
			return nil, err
		}
	}
	changed := a.weeklyReset(p, r.now)
	if !p.First {
		// The story clear count is used only for the one-time ticket reward.
		var cleared int
		err = tx.QueryRowContext(r, `SELECT JSON_LENGTH(CONVERT(UNCOMPRESS(snapshot) USING utf8mb4),'$.Best')
			FROM story_profiles WHERE uid=?`, r.uid).Scan(&cleared)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if p.GrantFirst(cleared) {
			changed = true
		}
	}
	if p.Rev == 0 || changed {
		if err = saveRoster(r, tx, p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func saveRoster(r request, tx *sql.Tx, p *roster.Profile) error {
	p.Rev++
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(r, `INSERT INTO roster_profiles(uid,snapshot) VALUES(?,?) AS new
		ON DUPLICATE KEY UPDATE snapshot=new.snapshot`, r.uid, raw)
	return err
}
