package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	chatPrefix  = "taf:world:"
	chatChannel = chatPrefix + "new"
	pageSize    = 50
)

var chatUnavailable = problem{503, "聊天服务暂时不可用"}

type message struct {
	ID   int64  `json:"id,string"`
	UID  string `json:"uid"`
	Name string `json:"name"`
	Text string `json:"text"`
	Time int64  `json:"time"`
}

type historyPage struct {
	List    []message `json:"list"`
	HasMore bool      `json:"hasMore"`
}

func validLine(s string, limit int) bool {
	if utf8.RuneCountInString(s) > limit {
		return false
	}
	visible := false
	for _, v := range s {
		if unicode.IsControl(v) || unicode.In(v, unicode.Zl, unicode.Zp, unicode.Bidi_Control) {
			return false
		}
		if !unicode.IsSpace(v) && !unicode.In(v, unicode.Cf, unicode.Mn) {
			visible = true
		}
	}
	return visible
}

func (a *api) sendChat(r request) (object, error) {
	var in struct {
		Name      string `json:"name"`
		Text      string `json:"text"`
		RequestID string `json:"requestId"`
	}
	if !utf8.Valid(r.body) || json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) {
		return nil, invalid
	}
	in.Name, in.Text = strings.TrimSpace(in.Name), strings.TrimSpace(in.Text)
	if !validLine(in.Name, 32) || !validLine(in.Text, 200) {
		return nil, problem{400, "昵称应为 1–32 字，消息应为 1–200 字单行文本"}
	}

	// Serialize retries per player. A committed retry bypasses the cooldown.
	var created bool
	data, err := a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		m := message{UID: r.uid}
		err := tx.QueryRowContext(r, `SELECT id,name,body,sent_ms FROM chat_messages WHERE uid=? AND request_id=?`, r.uid, in.RequestID).Scan(&m.ID, &m.Name, &m.Text, &m.Time)
		if err == nil {
			if m.Name != in.Name || m.Text != in.Text {
				return nil, problem{409, "请求编号已用于其他消息"}
			}
			return object{"message": m}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		ok, err := a.chat.cache.SetNX(r, chatPrefix+"rate:"+r.uid, "1", time.Second).Result()
		if err != nil {
			return nil, chatUnavailable
		}
		if !ok {
			return nil, problem{429, "发送太快，请稍后再试"}
		}

		// Keep the channel lock only for these two writes, never for Redis I/O.
		res, err := tx.ExecContext(r, "UPDATE chat_head SET last_id=LAST_INSERT_ID(last_id+1) WHERE channel=1")
		if err != nil {
			return nil, err
		}
		if m.ID, err = res.LastInsertId(); err != nil {
			return nil, err
		}
		m.Name, m.Text, m.Time = in.Name, in.Text, time.Now().UnixMilli()
		_, err = tx.ExecContext(r, `INSERT INTO chat_messages(id,uid,request_id,name,body,sent_ms) VALUES(?,?,?,?,?,?)`, m.ID, m.UID, in.RequestID, m.Name, m.Text, m.Time)
		created = err == nil
		return object{"message": m}, err
	})
	if err == nil && created {
		// The DB commit is authoritative. Listeners also catch up after missed notifications.
		if e := a.chat.cache.Publish(r, chatChannel, "1").Err(); e != nil {
			log.Printf("chat notify: %v", e)
		}
	}
	return data, err
}

func (h *Chat) history(r request) (object, error) {
	var in struct {
		Before string `json:"beforeId"`
		Limit  int    `json:"limit"`
	}
	if json.Unmarshal(r.body, &in) != nil || in.Limit < 0 || in.Limit > pageSize {
		return nil, invalid
	}
	if in.Limit == 0 {
		in.Limit = pageSize
	}
	var before int64
	if in.Before != "" {
		id, err := strconv.ParseInt(in.Before, 10, 64)
		if err != nil || id < 1 {
			return nil, invalid
		}
		before = id
	}
	p, err := h.page(r, before, in.Limit)
	return object{"list": p.List, "hasMore": p.HasMore}, err
}

func (h *Chat) head(ctx context.Context) (int64, error) {
	var id int64
	err := h.db.QueryRowContext(ctx, "SELECT last_id FROM chat_head WHERE channel=1").Scan(&id)
	return id, err
}

// Cache only the shared recent page. A versioned key prevents stale cache fills
// from overwriting a newer snapshot when a send races a cache miss.
func (h *Chat) page(ctx context.Context, before int64, limit int) (historyPage, error) {
	var p historyPage
	through := before - 1
	var key string
	if before == 0 {
		id, err := h.head(ctx)
		if err != nil {
			return p, err
		}
		through = id
		if limit == pageSize {
			key = fmt.Sprintf("%srecent:%d", chatPrefix, id)
			if raw, err := h.cache.Get(ctx, key).Bytes(); err == nil && json.Unmarshal(raw, &p) == nil && p.List != nil {
				return p, nil
			}
		}
	}
	rows, err := h.queryMessages(ctx, "WHERE id<=? ORDER BY id DESC LIMIT ?", through, limit+1)
	if err != nil {
		return p, err
	}
	p.HasMore = len(rows) > limit
	p.List = rows[:min(len(rows), limit)]
	slices.Reverse(p.List)
	if key != "" {
		raw, _ := json.Marshal(p)
		h.cache.Set(ctx, key, raw, 30*time.Second)
	}
	return p, nil
}

func (h *Chat) queryMessages(ctx context.Context, clause string, args ...any) ([]message, error) {
	rows, err := h.db.QueryContext(ctx, "SELECT id,uid,name,body,sent_ms FROM chat_messages "+clause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]message, 0)
	for rows.Next() {
		var m message
		if err = rows.Scan(&m.ID, &m.UID, &m.Name, &m.Text, &m.Time); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}
