package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"mystdio-deck/internal/api"
	"mystdio-deck/internal/db"
	"mystdio-deck/internal/icons"
	"mystdio-deck/internal/monitor"
	"mystdio-deck/internal/synmensis"
	"mystdio-deck/internal/translate"
)

func main() {
	port := getEnv("PORT", "8080")
	dataDir := getEnv("DATA_DIR", "./data")
	staticDir := getEnv("STATIC_DIR", "../frontend/dist")

	dbPath := filepath.Join(dataDir, "mystdio.db")
	iconDir := filepath.Join(dataDir, "icons")

	store, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("failed to open sqlite: %v", err)
	}
	defer store.Close()

	iconMgr, err := icons.NewManager(iconDir)
	if err != nil {
		log.Fatalf("failed to init icon manager: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	collector := monitor.NewCollector()
	collector.Start(ctx, 2*time.Second)

	transSvc := translate.NewService()
	repo, err := synmensis.ConfiguredStore(dataDir)
	if err != nil {
		log.Fatalf("failed to configure Synmensis: %v", err)
	}
	if err := synmensis.ImportLegacyLocal(ctx, repo, store, dataDir); err != nil {
		log.Fatal("failed to migrate local Deck documents")
	}
	srv := api.NewServer(store, collector, iconMgr, transSvc, staticDir, iconDir, nil, nil, repo)
	if err := srv.InitError(); err != nil {
		log.Fatal("failed to initialize Deck authentication or knowledge database")
	}
	srv.StartIndex(ctx)
	httpServer := &http.Server{
		Addr:              net.JoinHostPort(os.Getenv("DECK_BIND_HOST"), port),
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("MyStdio Deck listening on %s (data=%s)", httpServer.Addr, dataDir)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("shutting down MyStdio Deck...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = httpServer.Shutdown(shutdownCtx)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
