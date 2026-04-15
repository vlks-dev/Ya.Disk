package stt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client отправляет локальный файл на multipart-эндпоинт STT (совместимо с типичным Whisper: поле audio).
type Client struct {
	URL     string
	Timeout time.Duration
	HTTP    *http.Client
}

// Transcribe читает файл с диска и возвращает распознанный текст.
func (c *Client) Transcribe(localPath string) (string, error) {
	if strings.TrimSpace(c.URL) == "" {
		return "", fmt.Errorf("пустой STT URL")
	}
	f, err := os.Open(localPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("audio", filepath.Base(localPath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	// http.Client потокобезопасен: несколько горутин могут вызывать Transcribe параллельно.
	// Если HTTP задан снаружи (как в cmd/yadisk-worker) — используем его; не перетираем
	// из‑за Timeout, иначе на каждый вызов создавался бы новый Client.
	client := c.HTTP
	if client == nil {
		if c.Timeout > 0 {
			client = &http.Client{Timeout: c.Timeout}
		} else {
			client = http.DefaultClient
		}
	}

	req, err := http.NewRequest(http.MethodPost, c.URL, &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("stt %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("stt json: %w: %s", err, truncate(string(body), 500))
	}
	return strings.TrimSpace(out.Text), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
