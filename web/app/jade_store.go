package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"

	"taf-server/internal/jade"
	"taf-server/internal/roster"
)

// Mutations and request receipts share the player lock and MySQL transaction.
// Publish cache fills only after commit. A late fill cannot authorize a stale
// read: the expected digest always comes from the locked snapshot.
type jadeTx struct {
	request
	*sql.Tx
	*snapshotCache
	profile *jade.Ledger
	owner   *roster.Profile
}

func (a *api) withJade(r request, fn func(*jadeTx) (object, error)) (object, error) {
	return a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
		owner, err := a.rosterFor(r, tx)
		if err != nil {
			return nil, err
		}
		j := &jadeTx{request: r, Tx: tx, snapshotCache: c, owner: owner}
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
}

func (j *jadeTx) key(id string) string {
	prefix := "taf:jade:" + j.uid + ":"
	if id == "" {
		return prefix + "profile"
	}
	return prefix + "battle:" + id
}

func (j *jadeTx) snapshot(id string) ([]byte, error) {
	meta, body := "SELECT snapshot_hash FROM jade_profiles WHERE uid=?", "SELECT snapshot FROM jade_profiles WHERE uid=?"
	args := []any{j.uid}
	if id != "" {
		meta, body = "SELECT timeline_hash FROM jade_battles WHERE uid=? AND battle_id=?", "SELECT UNCOMPRESS(timeline) FROM jade_battles WHERE uid=? AND battle_id=?"
		args = append(args, id)
	}
	return j.readSnapshot(j, j.Tx, j.key(id), meta, body, args...)
}

// Read the equipped items under the player lock. Starting a story or duel
// must not issue starter jade or change the player's hunt formation.
func (j *jadeTx) equippedBonuses(t *jade.Tables) (map[int]jade.Bonus, error) {
	raw, err := j.snapshot("")
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ledger jade.Ledger
	if err = json.Unmarshal(raw, &ledger); err != nil {
		return nil, err
	}
	if err = t.CheckItems(ledger.Bag); err != nil {
		return nil, err
	}
	return t.Bonuses(&ledger), nil
}

func (j *jadeTx) save() error {
	raw, err := json.Marshal(j.profile)
	if err != nil {
		return err
	}
	j.put(j.key(""), raw)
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

// Keep pre-rolled loot out of public replays. Verify the complete private
// settlement document under the same player lock as reward delivery.
const settlementJSON = `CAST(JSON_OBJECT('ready',ready_ms,'region',region,'tier',tier,
	'win',win=1,'loot',loot,'dust',dust,'settled',settled=1,
	'pending',EXISTS(SELECT 1 FROM turn_sessions t WHERE t.battle_id=jade_battles.battle_id AND t.mode='abyss'))
	AS CHAR CHARACTER SET utf8mb4)`
const settlementRow = " FROM jade_battles WHERE uid=? AND battle_id=?"
const settlementBody = "SELECT " + settlementJSON + settlementRow

type jadeSettlement struct {
	Ready                 int64
	Region, Tier, Dust    int
	Win, Settled, Pending bool
	Loot                  []jade.Jade
}

func (j *jadeTx) settlementKey(id string) string {
	return "taf:jade:" + j.uid + ":settlement:" + id
}

func (j *jadeTx) cacheSettlement(id string) error {
	if j.client == nil {
		return nil
	}
	var raw []byte
	if err := j.QueryRowContext(j, settlementBody, j.uid, id).Scan(&raw); err != nil {
		return err
	}
	j.put(j.settlementKey(id), raw)
	return nil
}

func (j *jadeTx) settlement(id string) (jadeSettlement, error) {
	var result jadeSettlement
	raw, err := j.readSnapshot(j, j.Tx, j.settlementKey(id),
		"SELECT UNHEX(SHA2("+settlementJSON+",256))"+settlementRow, settlementBody, j.uid, id)
	if err == nil {
		err = json.Unmarshal(raw, &result)
	}
	return result, err
}
