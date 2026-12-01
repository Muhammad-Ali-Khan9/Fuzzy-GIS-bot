package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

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

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router.New(cfg, service.New(store, cfg)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("query API listening on http://%s", cfg.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
