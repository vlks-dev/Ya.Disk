package pipeline

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"yadisk-worker/internal/clients/ai"
	"yadisk-worker/internal/clients/stt"
	"yadisk-worker/internal/clients/telegram"
	"yadisk-worker/internal/config"
	"yadisk-worker/internal/storage"
	"yadisk-worker/internal/yandexdisk"
)

// Runner оркестрирует опрос Диска, STT, AI и Telegram.
type Runner struct {
	Cfg *config.Config

	Disk      *yandexdisk.Client
	GetToken  func(ctx context.Context) (string, error)
	Store     *storage.Store
	STT       *stt.Client
	AI        *ai.Client
	Telegram  *telegram.Client
	Log       *log.Logger
}

type promptData struct {
	Transcript string
}

// RunOnce выполняет один цикл: last-uploaded → фильтр → дедуп → скачать → stt → ai → tg.
func (r *Runner) RunOnce(ctx context.Context) error {
	token, err := r.GetToken(ctx)
	if err != nil {
		return err
	}
	r.Disk.AccessToken = token

	items, err := r.Disk.LastUploaded(r.Cfg.DiskLastUploadedLimit, r.Cfg.DiskMediaType)
	if err != nil {
		return fmt.Errorf("last-uploaded: %w", err)
	}

	for _, it := range items {
		if it.Type != "" && it.Type != "file" {
			continue
		}
		if !r.acceptAudio(&it) {
			if r.Log != nil {
				r.Log.Printf("пропуск (не аудио): %s %s", it.Path, it.MimeType)
			}
			continue
		}
		if it.Size > r.Cfg.MaxFileBytes {
			if r.Log != nil {
				r.Log.Printf("пропуск (размер): %s size=%d", it.Path, it.Size)
			}
			continue
		}
		rid := strings.TrimSpace(it.ResourceID)
		if rid == "" {
			if r.Log != nil {
				r.Log.Printf("пропуск (нет resource_id): %s", it.Path)
			}
			continue
		}

		ok, err := r.Store.IsProcessed(ctx, rid, it.Revision)
		if err != nil {
			return err
		}
		if ok {
			continue
		}

		if err := r.processOne(ctx, &it); err != nil {
			if r.Log != nil {
				r.Log.Printf("ошибка обработки %s: %v", it.Path, err)
			}
			continue
		}
	}
	return nil
}

func (r *Runner) acceptAudio(it *yandexdisk.Resource) bool {
	if !r.Cfg.RequireAudio {
		return true
	}
	mt := strings.ToLower(strings.TrimSpace(it.MimeType))
	if strings.HasPrefix(mt, "audio/") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(it.Name))
	for _, e := range r.Cfg.AllowedExts {
		if ext == e {
			return true
		}
	}
	return false
}

func (r *Runner) processOne(ctx context.Context, it *yandexdisk.Resource) error {
	href, err := r.Disk.DownloadHref(it.Path)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp("", "yadisk-audio-*"+filepath.Ext(it.Name))
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := r.Disk.DownloadFile(href, tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("скачивание: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	text, err := r.STT.Transcribe(tmpPath)
	if err != nil {
		return fmt.Errorf("stt: %w", err)
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("stt: пустой текст")
	}

	userPrompt, err := renderPrompt(r.Cfg.UserPromptTmpl, text)
	if err != nil {
		return err
	}
	summary, err := r.AI.Complete(r.Cfg.SystemPrompt, userPrompt)
	if err != nil {
		return fmt.Errorf("ai: %w", err)
	}

	msg := fmt.Sprintf("Файл: %s\n\n%s", it.Name, summary)
	threadID := r.Cfg.TelegramMessageThreadID
	if err := r.Telegram.SendMessage(r.Cfg.TelegramChatID, msg, threadID); err != nil {
		return fmt.Errorf("telegram: %w", err)
	}

	rid := strings.TrimSpace(it.ResourceID)
	if err := r.Store.MarkProcessed(ctx, rid, it.Revision, it.Path, it.Name); err != nil {
		return err
	}
	if r.Log != nil {
		r.Log.Printf("готово: %s", it.Path)
	}
	return nil
}

func renderPrompt(tmplStr, transcript string) (string, error) {
	t, err := template.New("user").Parse(tmplStr)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, promptData{Transcript: transcript}); err != nil {
		return "", err
	}
	return b.String(), nil
}

// Loop периодически вызывает RunOnce с интервалом из конфига.
func (r *Runner) Loop(ctx context.Context) error {
	tick := time.NewTicker(r.Cfg.DiskPollInterval)
	defer tick.Stop()

	if err := r.RunOnce(ctx); err != nil && r.Log != nil {
		r.Log.Printf("цикл: %v", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if err := r.RunOnce(ctx); err != nil && r.Log != nil {
				r.Log.Printf("цикл: %v", err)
			}
		}
	}
}
