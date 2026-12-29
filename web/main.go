package main

import (
	"context"
	"log"
	"os"
	"time"
	_ "time/tzdata" // Weekly reset rules require Asia/Shanghai in the minimal Alpine image.

	"taf-server/internal/store"
	"taf-server/web/app"

	"github.com/dobyte/due/v2"
)

func main() {
	addr := os.Getenv("TAF_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	cfg := app.Config{Addr: addr, Origins: os.Getenv("TAF_ORIGINS")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := store.Open(ctx, os.Getenv("TAF_DB_ADDR"), os.Getenv("TAF_DB_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	cfg.Chat, err = app.OpenChat(ctx, db, os.Getenv("TAF_REDIS_ADDR"), os.Getenv("TAF_REDIS_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	defer cfg.Chat.Close()
	repair, stopRepair := context.WithCancel(context.Background())
	defer stopRepair()
	go app.RunSnapshotRepair(repair, db, cfg.Chat)

	container := due.NewContainer()
	server, err := app.NewServer(db, cfg)
	if err != nil {
		log.Fatal(err)
	}
	container.Add(server)
	container.Serve()
}
