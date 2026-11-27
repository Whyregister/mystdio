package main

import (
	"context"
	"log"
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
	srv := api.NewServer(store, collector, iconMgr, transSvc, staticDir, iconDir)

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("MyStdio Deck listening on http://0.0.0.0:%s (data=%s)", port, dataDir)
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
