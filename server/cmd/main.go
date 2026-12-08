package main

import (
	"context"
	"log"

	"agri-api/config"
	"agri-api/repo"
	"agri-api/router"
	"agri-api/service"
)

func main() {
	cfg := config.Load()
	store, err := repo.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer store.Close()

	app := router.New(cfg, service.New(store, cfg))
	log.Printf("query API listening on http://%s (Fiber/fasthttp)", cfg.Addr)
	if err := app.Listen(cfg.Addr); err != nil {
		log.Fatal(err)
	}
}
