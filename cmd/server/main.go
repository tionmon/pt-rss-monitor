package main

import (
	"log"
	"net/http"

	"pt-rss-monitor/internal/app"
	"pt-rss-monitor/internal/config"
	"pt-rss-monitor/internal/store"
)

func main() {
	cfg := config.Load()

	db, err := store.Open(cfg)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	if err := db.InitSchema(cfg); err != nil {
		log.Fatalf("init database: %v", err)
	}

	server, err := app.New(cfg, db)
	if err != nil {
		log.Fatalf("create app: %v", err)
	}
	defer server.Close()

	log.Printf("PT RSS Monitor (Go) listening on http://0.0.0.0:%d", cfg.Port)
	if err := http.ListenAndServe(cfg.ListenAddr(), server); err != nil {
		log.Fatalf("listen: %v", err)
	}
}
