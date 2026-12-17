package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type board struct {
	Index    int `json:"index"`
	RuneType int `json:"runeType"`
}

func (b board) valid() bool {
	return b.Index >= 1 && b.Index <= 15 && (b.RuneType == 1 || b.RuneType == 2)
}

// TAF 1.1.49 uses the stage's round field, not the position in the stage list.
// Follow waveInfinite -> stage_id -> next_id in the regular and special map tables.
func (b board) maxWave() uint32 {
	switch b.Index {
	case 9:
		return 539
	case 11:
		return 387
	default:
		return 450
	}
}

type entry struct {
	UID    string `json:"uid"`
	Name   string `json:"name"`
	Wave   uint32 `json:"wave"`
	Score  uint64 `json:"score"`
	Secret string `json:"secret,omitempty"`
}

func (a *api) updateRank(r request) (object, error) {
	var in struct {
		board
		UID  string `json:"uid"`
		Data entry  `json:"data"`
	}
	if json.Unmarshal(r.body, &in) != nil || !in.valid() {
		return nil, invalid
	}
	e := in.Data
	if (in.UID != "" && in.UID != r.uid) || (e.UID != "" && e.UID != r.uid) {
		return nil, problem{403, "玩家身份不匹配"}
	}
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" || utf8.RuneCountInString(e.Name) > 32 || strings.IndexFunc(e.Name, unicode.IsControl) >= 0 ||
		e.Wave == 0 || e.Wave > in.maxWave() || e.Score > 9007199254740991 || e.Score%10 != 0 {
		return nil, invalid
	}
	// Legacy checksum only detects malformed submissions. Identity comes from the session.
	raw := fmt.Sprintf("%s%d%d", r.uid, e.Wave, e.Score)
	if base64.StdEncoding.EncodeToString([]byte(raw)) != e.Secret {
		return nil, invalid
	}

	// MySQL evaluates assignments left to right. Compare the old score before changing wave.
	_, err := a.db.ExecContext(r, `INSERT INTO ranks(map_index,rune_type,uid,name,wave,score)
        VALUES (?,?,?,?,?,?) AS incoming
        ON DUPLICATE KEY UPDATE
        name=IF((incoming.wave,incoming.score)>(ranks.wave,ranks.score),incoming.name,ranks.name),
        score=IF((incoming.wave,incoming.score)>(ranks.wave,ranks.score),incoming.score,ranks.score),
        wave=GREATEST(ranks.wave,incoming.wave)`, in.Index, in.RuneType, r.uid, e.Name, e.Wave, e.Score)
	return object{}, err
}

func (a *api) getRank(r request) (object, error) {
	var b board
	if json.Unmarshal(r.body, &b) != nil || !b.valid() {
		return nil, invalid
	}
	rows, err := a.db.QueryContext(r, `SELECT uid,name,wave,score FROM ranks
        WHERE map_index=? AND rune_type=? ORDER BY wave DESC,score DESC,uid LIMIT 100`, b.Index, b.RuneType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]entry, 0)
	for rows.Next() {
		var e entry
		if err = rows.Scan(&e.UID, &e.Name, &e.Wave, &e.Score); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return object{"list": list}, rows.Err()
}
