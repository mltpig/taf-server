package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
)

var requestID = regexp.MustCompile("^[A-Za-z0-9_-]{16,64}$")
var giftCode = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func (a *api) getCode(r request) (object, error) {
	var in struct {
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}
	if json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) || !giftCode.MatchString(in.Code) {
		return nil, invalid
	}
	return a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		var prev string
		err := tx.QueryRowContext(r, "SELECT input_code FROM gift_requests WHERE uid=? AND request_id=?", r.uid, in.RequestID).Scan(&prev)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(r, "INSERT INTO gift_requests(uid,request_id,input_code) VALUES(?,?,?)", r.uid, in.RequestID, in.Code)
			if err != nil {
				return nil, err
			}
			result, err := tx.ExecContext(r, `INSERT INTO gift_claims(uid,code,request_id,rewards)
                SELECT ?,g.code,?,g.rewards FROM gift_codes g
                LEFT JOIN gift_claims c ON c.uid=? AND c.code=g.code
                WHERE g.enabled AND (g.code=? OR ?='666') AND c.uid IS NULL`,
				r.uid, in.RequestID, r.uid, in.Code, in.Code)
			if err != nil {
				return nil, err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return nil, err
			}
			if n == 0 {
				return nil, problem{409, "兑换码无效或奖励已领取"}
			}
		case err != nil:
			return nil, err
		case prev != in.Code:
			return nil, problem{409, "请求编号已用于其他兑换码"}
		}
		// Replay the original snapshot on transport retries, even if the catalog has changed.
		rows, err := tx.QueryContext(r, "SELECT code,rewards FROM gift_claims WHERE uid=? AND request_id=?", r.uid, in.RequestID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		awards := map[string]string{}
		for rows.Next() {
			var code, rewards string
			if err = rows.Scan(&code, &rewards); err != nil {
				return nil, err
			}
			awards[code] = rewards
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if in.Code == "666" {
			return object{"code": object{}, "totalCode": awards}, nil
		}
		return object{"code": awards, "totalCode": ""}, nil
	})
}
