package app

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/store"
)

func TestBoard(t *testing.T) {
	for _, b := range []board{{0, 1}, {16, 2}, {11, 3}, {1, 0}} {
		if b.valid() {
			t.Fatalf("invalid leaderboard accepted: %+v", b)
		}
	}
	for i := 1; i <= 15; i++ {
		for n := 1; n <= 2; n++ {
			if !(board{i, n}).valid() {
				t.Fatal(i, n)
			}
		}
	}
}

func TestPublicRoutes(t *testing.T) {
	s, err := NewServer(nil, Config{Addr: "127.0.0.1:18080"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"login", "null", 400}, {"login", "{", 400}, {"getServerTime", "{}", 401}, {"getServerRank", "{}", 401}, {"getCode", "{}", 401}, {"updateServerRank", "{}", 401},
		{"jade/profile", "{}", 401}, {"jade/action", "{}", 401}, {"jade/start", "{}", 401}, {"jade/finish", "{}", 401},
	} {
		req := httptest.NewRequest("POST", "/api/v1/"+tc.path, bytes.NewBufferString(tc.body))
		res, err := s.Proxy().App().Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatal(tc.path, res.StatusCode)
		}
	}
}

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TAF_TEST_ADDR") == "" {
		t.Skip("make integration starts local MySQL")
	}
	db, err := store.Open(t.Context(), os.Getenv("TAF_TEST_ADDR"), os.Getenv("TAF_DB_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func testPostClient(t *testing.T, db *sql.DB, chat *Chat) func(string, string, object, int) object {
	t.Helper()
	s, err := NewServer(db, Config{Addr: "127.0.0.1:18080", Chat: chat})
	if err != nil {
		t.Fatal(err)
	}
	return func(path, token string, in object, want int) object {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := s.Proxy().App().Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var result struct {
			Status int
			Data   object
		}
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
			t.Fatal(path, res.StatusCode, err)
		}
		if res.StatusCode != want || result.Data["time"] == nil || (want == 200 && result.Status != 0) || (want != 200 && result.Status != want) {
			t.Fatalf("%s want %d got %d error=%v", path, want, res.StatusCode, result.Data["error"])
		}
		return result.Data
	}
}

func TestAPI(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	user := post("login", "", object{}, 200)
	other := post("login", "", object{}, 200)
	uid := user["uid"].(string)
	token := user["token"].(string)
	otherToken := other["token"].(string)
	post("getServerTime", "", object{}, 401)
	post("login", "", object{"guestKey": uid}, 401)
	again := post("login", "", object{"guestKey": user["guestKey"]}, 200)
	if again["uid"] != uid || again["token"] == token {
		t.Fatal("relogin")
	}
	if info := post("getServerTime", token, object{}, 200); info["verNum"] != float64(1149) || info["adMode"] != "free" {
		t.Fatal("version")
	}

	b := object{"index": 15, "runeType": 2}
	submit := func(wave, score int, auth string, want int) {
		secret := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s%d%d", uid, wave, score)))
		post("updateServerRank", auth, object{"index": 15, "runeType": 2, "uid": uid,
			"data": object{"name": "测试🐈", "wave": wave, "score": score, "secret": secret}}, want)
	}
	submit(4, 100, otherToken, 403)
	submit(4, 101, token, 400)
	submit(451, 100, token, 400)
	submit(4, 100, token, 200)
	submit(5, 50, token, 200)
	submit(5, 60, token, 200)
	submit(4, 200, token, 200)
	list := post("getServerRank", otherToken, b, 200)["list"].([]any)
	found := false
	for _, item := range list {
		e := item.(map[string]any)
		if e["uid"] == uid {
			found = e["wave"] == float64(5) && e["score"] == float64(60) && e["name"] == "测试🐈"
		}
	}
	if !found {
		t.Fatal("missing best score")
	}
	post("getServerRank", token, object{"index": 0, "runeType": 1}, 400)
	for _, item := range post("getServerRank", token, object{"index": 15, "runeType": 1}, 200)["list"].([]any) {
		if item.(map[string]any)["uid"] == uid {
			t.Fatal("mixed boards")
		}
	}

	// Force the top-100 boundary with tied waves and distinct scores.
	for i := 1; i <= 101; i++ {
		id := randomHex(16)
		if _, err := db.Exec("INSERT INTO players(uid,guest_hash) VALUES(?,?)", id, digest(randomHex(32))); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO ranks(map_index,rune_type,uid,name,wave,score) VALUES(1,1,?,'test',1,?)", id, i*10); err != nil {
			t.Fatal(err)
		}
	}
	top := post("getServerRank", token, object{"index": 1, "runeType": 1}, 200)["list"].([]any)
	if len(top) != 100 || top[0].(map[string]any)["score"] != float64(1010) || top[99].(map[string]any)["score"] != float64(20) {
		t.Fatal("unexpected top 100")
	}

	gift := object{"code": "tttttd", "requestId": randomHex(12)}
	first := post("getCode", token, gift, 200)
	retry := post("getCode", token, gift, 200)
	if !reflect.DeepEqual(first["code"], retry["code"]) {
		t.Fatal("gift retry")
	}
	post("getCode", token, object{"code": "666", "requestId": gift["requestId"]}, 409)
	post("getCode", token, object{"code": "tttttd", "requestId": randomHex(12)}, 409)
	all := post("getCode", token, object{"code": "666", "requestId": randomHex(12)}, 200)["totalCode"].(map[string]any)
	if len(all) != 27 || all["tttttd"] != nil {
		t.Fatal("batch gift")
	}
	post("getCode", token, object{"code": "666", "requestId": randomHex(12)}, 409)

	// Race independent requests for one code. One grant must win.
	a := api{db: db}
	out := make(chan error, 8)
	for range cap(out) {
		go func() {
			body, _ := json.Marshal(object{"code": "gogogo", "requestId": randomHex(16)})
			_, err := a.getCode(request{Context: t.Context(), uid: other["uid"].(string), body: body, now: time.Now()})
			out <- err
		}()
	}
	wins := 0
	for range cap(out) {
		if err := <-out; err == nil {
			wins++
		} else if p, ok := err.(problem); !ok || p.status != 409 {
			t.Errorf("concurrent claim: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("got %d winners", wins)
	}
	if _, err := db.Exec("UPDATE sessions SET expires_ms=0 WHERE uid=?", uid); err != nil {
		t.Fatal(err)
	}
	post("getServerTime", token, object{}, 401)
	post("login", "", object{"guestKey": user["guestKey"]}, 200)
	var sessions int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions WHERE uid=?", uid).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatal("expired session cleanup", sessions, err)
	}
}
