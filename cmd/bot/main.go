package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
)

type createTaskResponse struct {
	ID string `json:"id"`
}

type taskStatus struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	FilePath string `json:"file_path"`
	Error    string `json:"error"`
}

func main() {

	if err := godotenv.Load(); err != nil {
		log.Fatal("Файл .env не найден")
	}
	token := os.Getenv("TELEGRAM_BOT_TOKEN")
	if token == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN is not set")
	}

	apiBase := os.Getenv("API_BASE_URL")
	if apiBase == "" {
		apiBase = "http://localhost:8080"
	}

	publicBase := os.Getenv("PUBLIC_FILE_BASE_URL") // опционально, если есть внешний URL до /files

	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatalf("failed to create bot: %v", err)
	}

	log.Printf("Authorized on account %s", bot.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30

	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		if update.Message == nil {
			continue
		}

		if !update.Message.IsCommand() {
			continue
		}

		cmd := update.Message.Command()
		switch cmd {
		case "download":
			argsStr := strings.TrimSpace(update.Message.CommandArguments())
			parts := strings.Fields(argsStr)
			if len(parts) == 0 {
				msg := tgbotapi.NewMessage(update.Message.Chat.ID, msgUsage())
				bot.Send(msg)
				continue
			}

			videoURL := parts[0]
			kind := "video"
			if len(parts) > 1 {
				switch strings.ToLower(parts[1]) {
				case "audio", "a":
					kind = "audio"
				case "video", "v":
					kind = "video"
				}
			}

			go handleDownloadCommand(bot, apiBase, publicBase, update.Message.Chat.ID, videoURL, kind)
		case "start", "help":
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, msgHelp())
			bot.Send(msg)
		default:
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, msgUnknownCommand(cmd))
			bot.Send(msg)
		}
	}
}

func handleDownloadCommand(bot *tgbotapi.BotAPI, apiBase, publicBase string, chatID int64, videoURL, kind string) {
	startMsg := tgbotapi.NewMessage(chatID, fmt.Sprintf("%s\n%s\nФормат: %s", msgCreatingTask(), videoURL, humanKind(kind)))
	sent, err := bot.Send(startMsg)
	if err != nil {
		log.Printf("send start msg error: %v", err)
		return
	}

	taskID, err := createTask(apiBase, videoURL, kind)
	if err != nil {
		edit := tgbotapi.NewEditMessageText(chatID, sent.MessageID, msgCreateError(err))
		bot.Send(edit)
		return
	}

	edit := tgbotapi.NewEditMessageText(chatID, sent.MessageID, msgTaskCreated(taskID))
	bot.Send(edit)

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		st, err := getTaskStatus(apiBase, taskID)
		if err != nil {
			log.Printf("get status error: %v", err)
			continue
		}

		text := msgProgress(taskID, st)
		edit := tgbotapi.NewEditMessageText(chatID, sent.MessageID, text)
		bot.Send(edit)

		if st.Status == "done" {
			if st.FilePath != "" {
				// пробуем отправить файл локально
				doc := tgbotapi.NewDocument(chatID, tgbotapi.FilePath(st.FilePath))
				if _, err := bot.Send(doc); err != nil {
					log.Printf("send file error: %v", err)
					// если не получилось — пробуем отдать ссылку (если настроен PUBLIC_FILE_BASE_URL)
					if publicBase != "" {
						link := buildPublicFileURL(publicBase, st.FilePath)
						if link != "" {
							msg := tgbotapi.NewMessage(chatID, msgFileLink(link))
							bot.Send(msg)
						}
					}
				}
			}
			return
		}
		if st.Status == "error" {
			errText := st.Error
			if errText == "" {
				errText = "неизвестная ошибка"
			}
			edit := tgbotapi.NewEditMessageText(chatID, sent.MessageID, msgTaskError(taskID, errText))
			bot.Send(edit)
			return
		}
	}
}

func createTask(apiBase, url, kind string) (string, error) {
	body, _ := json.Marshal(map[string]string{
		"url":  url,
		"kind": kind,
	})
	resp, err := http.Post(apiBase+"/tasks", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("сервер вернул статус %s", resp.Status)
	}

	var r createTaskResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", err
	}
	return r.ID, nil
}

func getTaskStatus(apiBase, id string) (*taskStatus, error) {
	resp, err := http.Get(apiBase + "/tasks/" + id)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("сервер вернул статус %s", resp.Status)
	}
	var st taskStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Локализация и форматирование сообщений.

func msgUsage() string {
	return "Использование: /download <YouTube URL>"
}

func msgHelp() string {
	return "Я умею скачивать видео и аудио с YouTube.\n\n" +
		"Команды:\n" +
		"/download <YouTube URL> [video|audio] — создать задачу на скачивание\n" +
		"Примеры:\n" +
		"/download https://youtu.be/... \n" +
		"/download https://youtu.be/... audio"
}

func msgUnknownCommand(cmd string) string {
	if cmd == "" {
		return "Неизвестная команда. " + msgUsage()
	}
	return fmt.Sprintf("Неизвестная команда: /%s\n\n%s", cmd, msgUsage())
}

func msgCreatingTask() string {
	return "Создаю задачу на скачивание…"
}

func msgCreateError(err error) string {
	return "Ошибка создания задачи на сервере.\n" +
		"Подробности (для разработчика): " + err.Error()
}

func msgTaskCreated(id string) string {
	return fmt.Sprintf("Задача создана: %s\nСтатус: В очереди (0%%)", id)
}

func humanStatus(st *taskStatus) string {
	switch st.Status {
	case "pending":
		return "В очереди"
	case "downloading":
		return "Скачиваю"
	case "merging":
		return "Обрабатываю (склеиваю аудио и видео)"
	case "done":
		return "Готово"
	case "error":
		return "Ошибка"
	default:
		return st.Status
	}
}

func humanKind(kind string) string {
	switch strings.ToLower(kind) {
	case "audio":
		return "аудио (mp3)"
	default:
		return "видео"
	}
}

func msgProgress(id string, st *taskStatus) string {
	return fmt.Sprintf(
		"🎬 Задача: %s\nСтатус: %s\nПрогресс: %d%%",
		id,
		humanStatus(st),
		st.Progress,
	)
}

func msgTaskError(id, errText string) string {
	return fmt.Sprintf("❌ Задача %s завершилась с ошибкой:\n%s", id, errText)
}

func msgFileLink(link string) string {
	return "Файл слишком большой для отправки через Telegram или произошла ошибка отправки.\n" +
		"Ты можешь скачать его по ссылке:\n" + link
}

func buildPublicFileURL(publicBase, filePath string) string {
	if publicBase == "" || filePath == "" {
		return ""
	}
	base, err := url.Parse(publicBase)
	if err != nil {
		return ""
	}
	filename := filepath.Base(filePath)
	// ожидаем, что PUBLIC_FILE_BASE_URL уже указывает на /files
	base.Path = strings.TrimRight(base.Path, "/") + "/" + filename
	return base.String()
}


