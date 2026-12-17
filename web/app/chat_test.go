package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"taf-server/internal/store"
)

func TestChatLine(t *testing.T) {
	for _, s := range []string{"", "  ", "\u200b", "\u202Ehello", "abc\n123", "abc\u2028xyz", strings.Repeat("猫", 201)} {
		if validLine(s, 200) {
			t.Fatalf("invalid chat accepted %q", s)
		}
	}
	for _, s := range []string{"你好，世界！🎯", strings.Repeat("猫", 200), "🧑‍🚀"} {
		if !validLine(s, 200) {
			t.Fatalf("rejected %q", s)
		}
	}
}

type chatFrame struct {
	Type    string
	Message message
	historyPage
}

// Use two actual HTTP listeners with independent Redis subscribers.
func TestWorldChat(t *testing.T) {
	if os.Getenv("TAF_TEST_REDIS_ADDR") == "" || os.Getenv("TAF_TEST_ADDR") == "" {
		t.Skip("use make integration")
	}
	db, err := store.Open(t.Context(), os.Getenv("TAF_TEST_ADDR"), os.Getenv("TAF_DB_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	start := func() (string, *Chat) {
		t.Helper()
		hub, err := OpenChat(t.Context(), db, os.Getenv("TAF_TEST_REDIS_ADDR"), os.Getenv("TAF_REDIS_PASSWORD"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(hub.Close)
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewServer(db, Config{Addr: ln.Addr().String(), Chat: hub})
		if err != nil {
			t.Fatal(err)
		}
		app := s.Proxy().App()
		go func() {
			if err := app.Listener(ln); err != nil {
				t.Error(err)
			}
		}()
		t.Cleanup(func() { app.Shutdown() })
		return ln.Addr().String() + "/api/v1/", hub
	}
	one, hub := start()
	two, _ := start()
	client := http.Client{Timeout: 4 * time.Second}
	post := func(host, path, token string, in object, want int) object {
		t.Helper()
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest("POST", "http://"+host+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var envelope struct{ Data object }
		if err = json.NewDecoder(res.Body).Decode(&envelope); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s: want %d got %d: %v", path, want, res.StatusCode, envelope.Data["error"])
		}
		return envelope.Data
	}
	for _, path := range []string{"chat/history", "chat/send", "chat/ticket"} {
		post(one, path, "", object{}, 401)
	}
	alice := post(one, "login", "", object{}, 200)
	bob := post(two, "login", "", object{}, 200)
	a, b := alice["token"].(string), bob["token"].(string)
	ticket := func(token string) string {
		return post(one, "chat/ticket", token, object{}, 200)["ticket"].(string)
	}
	dial := func(host, token, origin string, status int) *websocket.Conn {
		t.Helper()
		ws, resp, err := websocket.DefaultDialer.Dial("ws://"+host+"chat/ws?ticket="+token, http.Header{"Origin": []string{origin}})
		if resp == nil || resp.StatusCode != status || (status == 101 && err != nil) {
			t.Fatalf("handshake: want %d, got %v: %v", status, resp, err)
		}
		if ws != nil {
			t.Cleanup(func() { ws.Close() })
		}
		return ws
	}
	read := func(c *websocket.Conn, kind string) chatFrame {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		var frame chatFrame
		if err := c.ReadJSON(&frame); err != nil || frame.Type != kind {
			t.Fatalf("read %s: %v %v", kind, frame, err)
		}
		return frame
	}

	const origin = "http://127.0.0.1:18081"
	expired := ticket(a)
	if err := hub.cache.Set(t.Context(), chatPrefix+"ticket:"+expired, time.Now().Add(-time.Minute).UnixMilli(), 30*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	dial(one, expired, origin, 401)
	short := ticket(a)
	if err := hub.cache.Set(t.Context(), chatPrefix+"ticket:"+short, time.Now().Add(500*time.Millisecond).UnixMilli(), 30*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	shortConn := dial(two, short, origin, 101)
	read(shortConn, "history")
	shortConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := shortConn.ReadMessage(); err == nil {
		t.Fatal("expired stream remained open")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("expired stream timed out instead of closing")
	}

	first := ticket(a)
	if ttl := hub.cache.TTL(t.Context(), chatPrefix+"ticket:"+first).Val(); ttl <= 0 || ttl > 30*time.Second {
		t.Fatal("bad ticket lifetime", ttl)
	}
	dial(one, first, "https://other.invalid", 403)
	ws1 := dial(one, first, origin, 101)
	dial(two, first, origin, 401)
	ws2 := dial(two, ticket(b), origin, 101)
	for _, ws := range []*websocket.Conn{ws1, ws2} {
		if initial := read(ws, "history"); initial.List == nil || len(initial.List) != 0 {
			t.Fatalf("history: %+v", initial)
		}
	}
	body := object{"name": " 阿明 ", "uid": bob["uid"], "text": "第一条🌱", "requestId": randomHex(16)}
	ack := post(one, "chat/send", a, body, 200)["message"].(map[string]any)
	if ack["uid"] != alice["uid"] || ack["name"] != "阿明" || ack["id"] != "1" {
		t.Fatal(ack)
	}
	if !reflect.DeepEqual(ack, post(two, "chat/send", a, body, 200)["message"]) {
		t.Fatal("retry mismatch")
	}
	body["text"] = "不同消息"
	post(one, "chat/send", a, body, 409)
	body["requestId"] = randomHex(16)
	post(two, "chat/send", a, body, 429)
	for _, ws := range []*websocket.Conn{ws1, ws2} {
		if msg := read(ws, "message").Message; msg.ID != 1 || msg.Text != "第一条🌱" || msg.UID != alice["uid"] {
			t.Fatal(msg)
		}
	}
	post(one, "chat/send", b, object{"name": "x", "text": "x\ny", "requestId": randomHex(16)}, 400)
	post(two, "chat/send", b, body, 200)
	for _, ws := range []*websocket.Conn{ws1, ws2} {
		if msg := read(ws, "message").Message; msg.ID != 2 || msg.UID != bob["uid"] {
			t.Fatal(msg)
		}
	}
	post(one, "chat/history", a, object{"beforeId": "bad"}, 400)
	post(one, "chat/history", a, object{"limit": 51}, 400)
	// Model a committed batch whose publisher died before sending notifications.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for id := 3; id <= 55; id++ {
		_, err = tx.Exec("INSERT INTO chat_messages(id,uid,request_id,name,body,sent_ms) VALUES(?,?,?,?,?,?)", id, alice["uid"], randomHex(12), "Alice", fmt.Sprint(id), time.Now().UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = tx.Exec("UPDATE chat_head SET last_id=55 WHERE channel=1"); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for id := 3; id <= 55; id++ {
		if m := read(ws1, "message").Message; m.ID != int64(id) {
			t.Fatal(m)
		}
	}
	ws1.Close()
	back := dial(one, ticket(a), origin, 101)
	page := read(back, "history")
	if len(page.List) != 50 || !page.HasMore || page.List[0].ID != 6 || page.List[49].ID != 55 {
		t.Fatal("bad initial page")
	}
	older := post(two, "chat/history", a, object{"beforeId": "6"}, 200)
	if len(older["list"].([]any)) != 5 || older["hasMore"] != false {
		t.Fatal("bad pagination")
	}
	if hub.cache.Exists(t.Context(), chatPrefix+"recent:55").Val() != 1 {
		t.Fatal("cache miss")
	}
	if err := hub.cache.Del(t.Context(), chatPrefix+"recent:55").Err(); err != nil {
		t.Fatal(err)
	}
	if got := post(two, "chat/history", b, object{}, 200); len(got["list"].([]any)) != 50 {
		t.Fatal("cold cache")
	}
}
