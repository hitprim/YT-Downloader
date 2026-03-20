package downloader

import (
	"bufio"
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"yt-downloader/internal/tasks"
)

type Queue struct {
	tasks       chan *tasks.Task
	store       tasks.Store
	DownloadDir string
}

func NewQueue(store tasks.Store, downloadDir string, concurrency int) *Queue {
	q := &Queue{
		tasks:       make(chan *tasks.Task, 1000),
		store:       store,
		DownloadDir: downloadDir,
	}
	for i := 0; i < concurrency; i++ {
		go q.workerLoop()
	}
	return q
}

func (q *Queue) Enqueue(t *tasks.Task) {
	q.tasks <- t
}

func (q *Queue) workerLoop() {
	for task := range q.tasks {
		_ = q.store.Update(task.ID, func(t *tasks.Task) {
			t.Status = tasks.StatusDownloading
			t.Progress = 0
			t.Error = ""
		})

		if err := q.runDownload(context.Background(), task); err != nil {
			log.Printf("download error for task %s: %v", task.ID, err)
			_ = q.store.Update(task.ID, func(t *tasks.Task) {
				t.Status = tasks.StatusError
				t.Error = err.Error()
			})
		}
	}
}

var progressRe = regexp.MustCompile(`(?i)\[download\]\s+([\d\.]+)%`)

func (q *Queue) runDownload(ctx context.Context, task *tasks.Task) error {
	ytDlpPath := strings.TrimSpace(os.Getenv("YTDLP_PATH"))
	if ytDlpPath == "" {
		ytDlpPath = "yt-dlp" // ищем в PATH, если переменная не задана
	}

	// Фикс проблем с русскими/юникодными названиями:
	// сохраняем файл в предсказуемое имя вида <taskID>.ext,
	// чтобы не парсить лог и не зависеть от кодировки консоли.
	outputTemplate := filepath.Join(q.DownloadDir, task.ID+".%(ext)s")

	args := []string{
		"--newline",
		"-o", outputTemplate,
	}

	// выбор режима в зависимости от kind
	if task.Kind == "audio" {
		// только аудио, конвертация в mp3
		args = append(args,
			"-x",
			"--audio-format", "mp3",
			"--audio-quality", "0", // наилучшее
		)
	} else {
		// видео по умолчанию — bestvideo+bestaudio с merge в mp4
		args = append(args,
			"--merge-output-format", "mp4",
		)
	}

	args = append(args, task.URL)

	cmd := exec.CommandContext(ctx, ytDlpPath, args...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		return err
	}

	scanner := bufio.NewScanner(stdout)

	for scanner.Scan() {
		line := scanner.Text()

		if m := progressRe.FindStringSubmatch(line); len(m) == 2 {
			if p, err := parsePercent(m[1]); err == nil {
				_ = q.store.Update(task.ID, func(t *tasks.Task) {
					t.Progress = p
				})
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}

	if err := cmd.Wait(); err != nil {
		return err
	}

	// Пытаемся найти итоговый файл по маске <taskID>.* в папке downloads.
	var lastFilePath string
	matches, _ := filepath.Glob(filepath.Join(q.DownloadDir, task.ID+".*"))
	if len(matches) > 0 {
		lastFilePath = matches[0]
	}

	_ = q.store.Update(task.ID, func(t *tasks.Task) {
		t.Status = tasks.StatusDone
		t.Progress = 100
		t.FilePath = lastFilePath
	})

	return nil
}

func parsePercent(s string) (int, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if f < 0 {
		f = 0
	}
	if f > 100 {
		f = 100
	}
	return int(f + 0.5), nil
}

// simple helper to avoid unused import/time for now
var _ = time.Second

