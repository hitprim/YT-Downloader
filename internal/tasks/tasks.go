package tasks

import (
	"errors"
	"sync"
	"time"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusDownloading       = "downloading"
	StatusMerging           = "merging"
	StatusDone              = "done"
	StatusError             = "error"
)

type Task struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Kind      string    `json:"kind"`     // "video" or "audio"
	Status    Status    `json:"status"`
	Progress  int       `json:"progress"` // 0-100
	FilePath  string    `json:"file_path"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Store interface {
	Create(t *Task)
	Get(id string) (*Task, bool)
	Update(id string, fn func(t *Task)) error
}

type InMemoryStore struct {
	mu    sync.RWMutex
	tasks map[string]*Task
}

func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{
		tasks: make(map[string]*Task),
	}
}

func (s *InMemoryStore) Create(t *Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[t.ID] = t
}

func (s *InMemoryStore) Get(id string) (*Task, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	return t, ok
}

func (s *InMemoryStore) Update(id string, fn func(t *Task)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return errors.New("task not found")
	}
	fn(t)
	return nil
}

