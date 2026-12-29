package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestAccountStrictLogin(t *testing.T) {
	server, err := NewServer(nil, Config{Addr: "127.0.0.1:18080"})
	if err != nil {
		t.Fatal(err)
	}
	// Use raw JSON so that duplicate keys cannot be hidden by a map.
	for _, body := range []string{
		`{"account":""}`, `{"account":null}`, `{"guestKey":null}`, `{"guestKey":""}`, `{"account":123}`, `{"account":true}`,
		`{"account":{"uid":"a1"}}`, `{"account":["a1"]}`, `{"account":" a1"}`, `{"account":"１a"}`, `{"account":"hello"}`,
		`{"account":"123"}`, `{"account":"Hero1","account":"Hero2"}`, `{"guestKey":"a","guestKey":"a"}`,
		`{"account":"Hero1","guestKey":""}`, `{"guestKey":"abc","account":"Hero1"}`, `{"guestKey":null,"account":"Hero1"}`,
		`{"account":"Hero1","uid":"x"}`, `{"account":"Hero1","token":"x"}`, `{"Account":"Hero1"}`, `{"password":"p"}`,
		`{"account":"Hero1","acc\u006funt":"Hero1"}`, `{"account":"Hero1"}{}`, `{"uid":"abc"}`, `{"guestKey":"k","extra":null}`,
	} {
		req := httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := server.Proxy().App().Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Fatalf("unexpected status %d for %s", res.StatusCode, body)
		}
	}
}

func TestAccountLoginAndIsolation(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	name := "Hero1" + randomHex(8)
	normalized := strings.ToLower(name)
	first := post("login", "", object{"account": name}, 200)
	uid, token := first["uid"].(string), first["token"].(string)
	if len(first) != 5 || first["account"] != normalized || len(uid) != 32 || len(token) != 64 ||
		first["expiresAt"].(float64) <= first["time"].(float64) {
		t.Fatal("unexpected named login fields")
	}
	p := post("roster/profile", token, object{}, 200)["profile"].(map[string]any)
	if p["counted"] != 5.0 || p["tickets"] != 50.0 || p["draws"] != 0.0 {
		t.Fatal("expected five heroes and fifty unused tickets")
	}
	draw := post("roster/action", token, object{"requestId": randomHex(16), "rev": p["rev"], "op": "draw", "count": 10}, 200)
	drawn := rosterFromReply(t, draw)
	if drawn.Tickets != 40 || drawn.Draws != 10 || drawn.Choices != 1 || drawn.Wishes != 1 {
		t.Fatal("starter recruitment", drawn)
	}
	signed := post("roster/action", token, object{"requestId": randomHex(16), "rev": drawn.Rev, "op": "signin"}, 200)
	post = testPostClient(t, db, nil)
	second := post("login", "", object{"account": strings.ToUpper(name)}, 200)
	if second["account"] != normalized || second["uid"] != uid || second["token"] == token || len(second) != 5 {
		t.Fatal("relogin changed account or reused token")
	}
	resumed := post("roster/profile", second["token"].(string), object{}, 200)
	if !reflect.DeepEqual(signed["profile"], resumed["profile"]) {
		t.Fatal("relogin lost the roster")
	}
	other := post("login", "", object{"account": name + "2"}, 200)
	fresh := rosterFromReply(t, post("roster/profile", other["token"].(string), object{}, 200))
	if other["uid"] == uid || fresh.Count() != 5 || fresh.Tickets != 50 || fresh.Draws != 0 {
		t.Fatal("accounts shared progress")
	}
	guest := post("login", "", object{}, 200)
	if guest["account"] != nil || guest["guestKey"] == nil || guest["uid"] == uid {
		t.Fatal("guest and named session mixed")
	}
	if post("login", "", object{"guestKey": guest["guestKey"]}, 200)["uid"] != guest["uid"] {
		t.Fatal("guest login failed")
	}
	post("login", "", object{"guestKey": normalized}, 401)
	post("login", "", object{"guestKey": guest["guestKey"], "account": normalized}, 400)
	// Even an exact match for the synthetic guest_hash of a named player
	// must not open that account through the legacy lookup.
	fakeKey := randomHex(32)
	if _, err := db.ExecContext(t.Context(), "UPDATE players SET guest_hash=? WHERE uid=?", digest(fakeKey), uid); err != nil {
		t.Fatal(err)
	}
	post("login", "", object{"guestKey": fakeKey}, 401)
	if post("login", "", object{"account": normalized}, 200)["uid"] != uid {
		t.Fatal("guest hash changed identity")
	}
	for _, op := range []string{"pvp/profile", "story/profile", "jade/profile", "roster/profile"} {
		raw, err := json.Marshal(post(op, second["token"].(string), object{}, 200))
		if err != nil || bytes.Contains(raw, []byte(normalized)) || bytes.Contains(raw, []byte(name)) {
			t.Fatal(op, "exposed login account", err)
		}
	}
}

func TestAccountConcurrentFirstLogin(t *testing.T) {
	db := testDatabase(t)
	// Independent HTTP server instances sharing SQL must agree without
	// depending on process-local mutexes or an external cache.
	servers, err := NewServer(db, Config{Addr: "127.0.0.1:18080"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewServer(db, Config{Addr: "127.0.0.1:18081"})
	if err != nil {
		t.Fatal(err)
	}
	var before int
	if err = db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM players").Scan(&before); err != nil {
		t.Fatal(err)
	}
	name := "hero1" + randomHex(8)
	const n = 16
	var outcomes [n]struct {
		Status int
		Data   object
	}
	var errs [n]error
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			s, alias := servers, name
			if i%2 == 1 {
				s, alias = other, strings.ToUpper(name)
			}
			req := httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"account":"`+alias+`"}`))
			req.Header.Set("Content-Type", "application/json")
			<-start
			res, e := s.Proxy().App().Test(req)
			if e != nil {
				errs[i] = e
				return
			}
			defer res.Body.Close()
			errs[i] = json.NewDecoder(res.Body).Decode(&outcomes[i])
		})
	}
	close(start)
	wg.Wait()
	var uid string
	tokens := map[string]bool{}
	for i, result := range outcomes {
		if errs[i] != nil || result.Status != 0 || result.Data["account"] != name {
			t.Fatalf("login %d status=%d err=%v", i, result.Status, errs[i])
		}
		if uid == "" {
			uid = result.Data["uid"].(string)
		}
		token := result.Data["token"].(string)
		if result.Data["uid"] != uid || len(token) != 64 || tokens[token] {
			t.Fatal("duplicate player or reused session")
		}
		tokens[token] = true
	}
	var after, owners, sessions int
	err = db.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM players),
		(SELECT COUNT(*) FROM named_accounts WHERE account_hash=? AND uid=?),
		(SELECT COUNT(*) FROM sessions WHERE uid=?)`, digest(name), uid, uid).Scan(&after, &owners, &sessions)
	if err != nil || after != before+1 || owners != 1 || sessions != n {
		t.Fatal("orphan player or missing session", before, after, owners, sessions, err)
	}
}
