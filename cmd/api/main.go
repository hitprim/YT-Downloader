package main

import (
	"context"
	"log"
	"math/rand"
	"os"
	"os/signal"
	"syscall"
	"time"

	"yt-downloader/internal/downloader"
	"yt-downloader/internal/httpserver"
	"yt-downloader/internal/tasks"
)

func main() {
	rand.Seed(time.Now().UnixNano())

	downloadDir := "downloads"
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		log.Fatalf("cannot create downloads dir: %v", err)
	}

	store := tasks.NewInMemoryStore()
	queue := downloader.NewQueue(store, downloadDir, 3)

	srv := httpserver.StartHTTPServer(":8080", downloadDir, store, queue)

	stopCleaner := make(chan struct{})
	go httpserver.StartCleaner(downloadDir, 24*time.Hour, stopCleaner)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("shutting down...")
	close(stopCleaner)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpserver.ShutdownServer(ctx, srv)
}

