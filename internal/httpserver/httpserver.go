package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"yt-downloader/internal/downloader"
	"yt-downloader/internal/tasks"
)

type App struct {
	Store       tasks.Store
	Queue       *downloader.Queue
	DownloadDir string
}

func (a *App) routes() http.Handler {
	r := chi.NewRouter()

	r.Post("/tasks", a.handleCreateTask)
	r.Get("/tasks/{id}", a.handleGetTask)

	fs := http.FileServer(http.Dir(a.DownloadDir))
	r.Handle("/files/*", http.StripPrefix("/files/", fs))

	return r
}

type createTaskRequest struct {
	URL  string `json:"url"`
	Kind string `json:"kind"` // "video" or "audio"
}

type createTaskResponse struct {
	ID string `json:"id"`
}

func (a *App) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.URL == "" {
		http.Error(w, "url is required", http.StatusBadRequest)
		return
	}

	kind := req.Kind
	if kind == "" {
		kind = "video"
	}
	if kind != "video" && kind != "audio" {
		http.Error(w, "kind must be 'video' or 'audio'", http.StatusBadRequest)
		return
	}

	id := uuid.NewString()
	task := &tasks.Task{
		ID:        id,
		URL:       req.URL,
		Kind:      kind,
		Status:    tasks.StatusPending,
		Progress:  0,
		CreatedAt: time.Now(),
	}
	a.Store.Create(task)
	a.Queue.Enqueue(task)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(createTaskResponse{ID: id})
}

func (a *App) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	task, ok := a.Store.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(task)
}

func StartHTTPServer(addr, downloadDir string, store tasks.Store, q *downloader.Queue) *http.Server {
	app := &App{
		Store:       store,
		Queue:       q,
		DownloadDir: downloadDir,
	}
	srv := &http.Server{
		Addr:    addr,
		Handler: app.routes(),
	}
	go func() {
		log.Printf("HTTP server listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()
	return srv
}

func StartCleaner(downloadDir string, maxAge time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			now := time.Now()
			entries, err := os.ReadDir(downloadDir)
			if err != nil {
				log.Printf("cleaner: readdir error: %v", err)
				continue
			}
			for _, e := range entries {
				info, err := e.Info()
				if err != nil {
					continue
				}
				if now.Sub(info.ModTime()) > maxAge {
					fp := filepath.Join(downloadDir, e.Name())
					if err := os.Remove(fp); err == nil {
						log.Printf("cleaner: removed %s", fp)
					}
				}
			}
		case <-stop:
			return
		}
	}
}

func ShutdownServer(ctx context.Context, srv *http.Server) {
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("server shutdown error: %v", err)
	}
}

