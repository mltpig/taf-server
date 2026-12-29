package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"

	"github.com/redis/go-redis/v9"
)

func snapshotFixture(t *testing.T) (*sql.DB, *Chat) {
	t.Helper()
	if os.Getenv("TAF_TEST_REDIS_ADDR") == "" {
		t.Skip("use make integration")
	}
	db := testDatabase(t)
	hub, err := OpenChat(t.Context(), db, os.Getenv("TAF_TEST_REDIS_ADDR"), os.Getenv("TAF_REDIS_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	return db, hub
}

func checkSnapshot(t *testing.T, db *sql.DB, hub *Chat, key, query string, args ...any) []byte {
	t.Helper()
	var raw []byte
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	cached, err := hub.cache.Get(t.Context(), key).Bytes()
	if err != nil || len(raw) == 0 || !bytes.Equal(raw, cached) {
		t.Fatal("snapshot mismatch", key, err)
	}
	if ttl := hub.cache.TTL(t.Context(), key).Val(); ttl < time.Minute || ttl > 30*time.Minute {
		t.Fatal("snapshot ttl", ttl)
	}
	return raw
}

func TestPVPRedisSnapshots(t *testing.T) {
	db, hub := snapshotFixture(t)
	ctx := t.Context()
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	seedFullRoster(t, db, user["uid"].(string))
	uid, token := user["uid"].(string), user["token"].(string)
	otherLogin := post("login", "", object{}, 200)
	seedFullRoster(t, db, otherLogin["uid"].(string))
	other := otherLogin["token"].(string)
	profile := "taf:pvp:" + uid + ":profile"
	post("pvp/profile", token, object{}, 200)
	staleProfile := checkSnapshot(t, db, hub, profile, pvpDocumentQuery, uid)
	waiting := roomFrom(t, post("pvp/create", token, object{"requestId": randomHex(16)}, 200))
	checkSnapshot(t, db, hub, profile, pvpDocumentQuery, uid)
	key := pvpRoomKey(waiting.ID)
	roomBytes := func() []byte {
		return checkSnapshot(t, db, hub, key, "SELECT UNCOMPRESS(snapshot) FROM pvp_rooms WHERE id=?", waiting.ID)
	}
	staleRoom := roomBytes()
	post("pvp/join", other, object{"requestId": randomHex(16), "code": waiting.Code}, 200)
	order := pvpOrder(waiting.ID, 1, 0, 0)
	locked := roomFrom(t, post("pvp/order", token, order, 200))
	expected := roomBytes()
	if err := hub.cache.MSet(ctx, profile, staleProfile, key, staleRoom).Err(); err != nil {
		t.Fatal(err)
	}
	post = testPostClient(t, db, hub)
	if !reflect.DeepEqual(locked, roomFrom(t, post("pvp/profile", token, object{}, 200))) {
		t.Fatal("late cache fill changed the locked order")
	}
	checkSnapshot(t, db, hub, profile, pvpDocumentQuery, uid)
	if !bytes.Equal(roomBytes(), expected) {
		t.Fatal("room was not repaired")
	}
	if err := hub.cache.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	post("pvp/order", token, pvpOrder(waiting.ID, 1, 0, 0), 409)
	if hub.cache.Exists(ctx, key).Val() != 0 {
		t.Fatal("failed transaction published a cache fill")
	}
	view := roomFrom(t, post("pvp/profile", other, object{}, 200))
	if view.Mine != nil || view.Locked != [2]bool{true, false} {
		t.Fatal("other seat saw the private order")
	}
	roomBytes()
	if err := hub.cache.Set(ctx, key, "{}", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	next := roomFrom(t, post("pvp/order", other, pvpOrder(waiting.ID, 1, 0, 0), 200))
	if next.Battle.Round != 2 || bytes.Equal(roomBytes(), expected) {
		t.Fatal("corrupt room blocked settlement")
	}
	cancelTokenLogin := post("login", "", object{}, 200)
	seedFullRoster(t, db, cancelTokenLogin["uid"].(string))
	cancelToken := cancelTokenLogin["token"].(string)
	invite := roomFrom(t, post("pvp/create", cancelToken, object{"requestId": randomHex(16)}, 200))
	post("pvp/leave", cancelToken, pvpLeave(invite.ID, "waiting"), 200)
	if hub.cache.Exists(ctx, pvpRoomKey(invite.ID)).Val() != 0 {
		t.Fatal("canceled room was retained")
	}
}

func TestSnapshotRepairAfterRedisOutage(t *testing.T) {
	db, hub := snapshotFixture(t)
	ctx := t.Context()
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	seedFullRoster(t, db, user["uid"].(string))
	uid, token := user["uid"].(string), user["token"].(string)
	key := "taf:jade:" + uid + ":profile"
	post("jade/profile", token, object{}, 200)
	const query = "SELECT snapshot FROM jade_profiles WHERE uid=?"
	before := checkSnapshot(t, db, hub, key, query, uid)
	// A disabled connection pool exercises the failure path without ever
	// stopping the shared Redis instance or affecting other tests.
	offline := redis.NewClient(hub.cache.Options())
	if err := offline.Close(); err != nil {
		t.Fatal(err)
	}
	down := testPostClient(t, db, &Chat{cache: offline})
	for _, op := range []string{"equip", "remove", "equip"} {
		down("jade/action", token, object{"op": op, "uid": 1, "id": 10001, "requestId": randomHex(16)}, 200)
	}
	var mysql, queued []byte
	if err := db.QueryRowContext(ctx, query, uid).Scan(&mysql); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT UNCOMPRESS(payload) FROM snapshot_outbox WHERE cache_key=?", key).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mysql, queued) || bytes.Equal(mysql, before) {
		t.Fatal("missing latest committed version")
	}
	if n, err := publishSnapshots(ctx, db, offline, []string{key}); n != 0 || err == nil {
		t.Fatal("failed publication acknowledged", n, err)
	}
	a := api{db: db, chat: hub}
	r := request{Context: ctx, uid: uid}
	// A failed mutation must not displace a successfully committed repair.
	_, err := a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
		c.put(key, nil)
		return nil, invalid
	})
	if !errors.Is(err, invalid) {
		t.Fatal(err)
	}
	publish := func() int {
		t.Helper()
		n, err := publishSnapshots(ctx, db, hub.cache, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if publish() != 1 || publish() != 0 {
		t.Fatal("missing or duplicate publication")
	}
	checkSnapshot(t, db, hub, key, query, uid)
	actual := post("jade/profile", token, object{}, 200)["profile"]
	var expected any
	if err := json.Unmarshal(mysql, &expected); err != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatal("unexpected state after recovery", err)
	}
}

func TestLegacyTurnSnapshotCache(t *testing.T) {
	db, hub := snapshotFixture(t)
	ctx := t.Context()
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	uid, token := user["uid"].(string), user["token"].(string)
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := api{db: db, chat: hub, jade: tables}
	in := object{"requestId": randomHex(16), "team": []int{10002, 10007, 10001, 10017}, "cells": []int{5, 1, 3, 6}, "region": 0, "tier": 0, "spirit": 1,
		"strategy": object{"mode": "manual", "skills": []int{7, 4, 8}, "rules": []string{"always", "open", "ultimate"}}}
	id := seedLegacyHunt(t, &a, uid, in)
	decision := "taf:jade:" + uid + ":decision:" + id
	battle := "taf:jade:" + uid + ":battle:" + id
	const session = "SELECT UNCOMPRESS(snapshot) FROM turn_sessions WHERE battle_id=?"
	const timeline = "SELECT UNCOMPRESS(timeline) FROM jade_battles WHERE uid=? AND battle_id=?"
	before := checkSnapshot(t, db, hub, decision, session, id)
	checkSnapshot(t, db, hub, battle, timeline, uid, id)
	if err := hub.cache.Set(ctx, decision, "{}", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	cast := object{"requestId": randomHex(16), "battleId": id, "after": 1, "skill": 7, "target": 10001}
	step := post("jade/command", token, cast, 200)["battle"].(map[string]any)
	if bytes.Equal(before, checkSnapshot(t, db, hub, decision, session, id)) {
		t.Fatal("decision did not advance")
	}
	if err := hub.cache.Set(ctx, decision, before, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	post("jade/command", token, object{"requestId": randomHex(16), "battleId": id, "after": len(step["events"].([]any)), "skill": 0, "auto": true}, 200)
	if hub.cache.Exists(ctx, decision).Val() != 0 {
		t.Fatal("finished decision was retained")
	}
	checkSnapshot(t, db, hub, battle, timeline, uid, id)
	key := "taf:jade:" + uid + ":settlement:" + id
	original := checkSnapshot(t, db, hub, key, settlementBody, uid, id)
	if err := hub.cache.Set(ctx, key, `{"win":true,"settled":true,"dust":99999}`, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	finish := object{"battleId": id}
	post("jade/finish", token, finish, 409)
	if _, err := db.ExecContext(ctx, "UPDATE jade_battles SET ready_ms=0 WHERE uid=? AND battle_id=?", uid, id); err != nil {
		t.Fatal(err)
	}
	first := post("jade/finish", token, finish, 200)
	settled := checkSnapshot(t, db, hub, key, settlementBody, uid, id)
	if bytes.Equal(original, settled) || first["dust"] == 99999.0 {
		t.Fatal("settlement was not authorized by MySQL")
	}
	if err := hub.cache.Set(ctx, key, original, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if again := post("jade/finish", token, finish, 200); !reflect.DeepEqual(first["profile"], again["profile"]) || !bytes.Equal(settled, checkSnapshot(t, db, hub, key, settlementBody, uid, id)) {
		t.Fatal("late cache fill repeated settlement")
	}

}
