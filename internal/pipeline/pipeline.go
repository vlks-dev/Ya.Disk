package pipeline

import (
	"context"
	"fmt"
	"html"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/template"
	"time"

	"yadisk-worker/internal/audioutil"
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

	Disk     *yandexdisk.Client
	GetToken func(ctx context.Context) (string, error)
	Store    *storage.Store
	STT      *stt.Client
	AI       *ai.Client
	Telegram *telegram.Client
	Log      *log.Logger
}

type promptData struct {
	Transcript string
}

// RunOnce выполняет один цикл: last-uploaded → фильтр → дедуп → пул воркеров: скачать → stt → ai → tg.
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

	var jobs []yandexdisk.Resource
	for i := range items {
		it := &items[i]
		if it.Type != "" && it.Type != "file" {
			continue
		}
		if !r.acceptAudio(it) {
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
		jobs = append(jobs, *it)
	}

	if len(jobs) == 0 {
		return nil
	}

	n := r.Cfg.PipelineWorkers
	if n > len(jobs) {
		n = len(jobs)
	}

	jobCh := make(chan yandexdisk.Resource, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	var wg sync.WaitGroup
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for res := range jobCh {
				if ctx.Err() != nil {
					return
				}
				job := res
				if err := r.processOne(ctx, &job); err != nil {
					if r.Log != nil {
						r.Log.Printf("ошибка обработки %s: %v", job.Path, err)
					}
				}
			}
		}()
	}
	wg.Wait()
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
	if err := ctx.Err(); err != nil {
		return err
	}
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

	rid := strings.TrimSpace(it.ResourceID)

	if r.Cfg.MinCallDurationSec > 0 {
		dur, ok, derr := audioutil.Duration(tmpPath)
		if derr != nil && r.Log != nil {
			r.Log.Printf("длительность %s: %v", it.Path, derr)
		}
		if !ok {
			if r.Cfg.MinCallDurationSkipUnknown {
				if r.Log != nil {
					r.Log.Printf("пропуск (длительность неизвестна): %s", it.Path)
				}
				return r.Store.MarkProcessed(ctx, rid, it.Revision, it.Path, it.Name)
			}
		} else {
			minD := time.Duration(r.Cfg.MinCallDurationSec * float64(time.Second))
			if dur <= minD {
				if r.Log != nil {
					r.Log.Printf("пропуск (звонок не длиннее %v): %s факт=%v", minD, it.Path, dur)
				}
				return r.Store.MarkProcessed(ctx, rid, it.Revision, it.Path, it.Name)
			}
		}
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
	summary, aiErr := r.AI.Complete(r.Cfg.SystemPrompt, userPrompt)
	threadID := r.Cfg.TelegramMessageThreadID
	var htmlMsg string
	if aiErr != nil {
		htmlMsg = fallbackTelegramHTML(it.Name, text, aiErr)
		if r.Log != nil {
			r.Log.Printf("ai ошибка, в Telegram резюме+транскрипт (blockquote): %s: %v", it.Path, aiErr.Error())
		}
	} else {
		htmlMsg = successTelegramHTML(it.Name, summary, text)
	}
	if err := r.Telegram.SendMessageHTML(r.Cfg.TelegramChatID, htmlMsg, threadID); err != nil {
		if aiErr != nil {
			return fmt.Errorf("ai: %w; telegram: %w", aiErr, err)
		}
		return fmt.Errorf("telegram: %w", err)
	}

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

const telegramHTMLMax = 4000 // запас до лимита 4096 символов

func clipEscaped(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max < 4 {
		return "..."
	}
	return s[:max-3] + "..."
}

// successTelegramHTML — резюме AI и полный транскрипт в <blockquote> (цитата в Telegram).
func successTelegramHTML(fileName, summary, transcript string) string {
	nameEsc := html.EscapeString(fileName)
	sumEsc := html.EscapeString(strings.TrimSpace(summary))
	transEsc := html.EscapeString(transcript)
	const head = "📞 <b>%s</b>\n\n<b>Резюме</b>\n%s\n\n<b>Транскрипт</b>\n\n<blockquote>%s</blockquote>"
	sumMax := (telegramHTMLMax - 256) / 2
	transMax := telegramHTMLMax - 256 - sumMax
	if transMax < 120 {
		transMax = 120
		sumMax = telegramHTMLMax - 256 - transMax
	}
	sumEsc = clipEscaped(sumEsc, sumMax)
	transEsc = clipEscaped(transEsc, transMax)
	msg := fmt.Sprintf(head, nameEsc, sumEsc, transEsc)
	for len(msg) > telegramHTMLMax && (len(sumEsc) > 80 || len(transEsc) > 80) {
		if len(transEsc) >= len(sumEsc) {
			transEsc = clipEscaped(transEsc, len(transEsc)*4/5)
		} else {
			sumEsc = clipEscaped(sumEsc, len(sumEsc)*4/5)
		}
		msg = fmt.Sprintf(head, nameEsc, sumEsc, transEsc)
	}
	return msg
}

func fallbackTelegramHTML(fileName, transcript string, aiErr error) string {
	nameEsc := html.EscapeString(fileName)
	transEsc := html.EscapeString(transcript)
	errEsc := html.EscapeString(aiErr.Error())
	prefix := fmt.Sprintf("📞 <b>%s</b>\n\n<b>Резюме недоступно</b> (%s)\n\n<b>Транскрипт</b>\n\n<blockquote>", nameEsc, errEsc)
	suffix := "</blockquote>"
	maxTrans := telegramHTMLMax - len(prefix) - len(suffix)
	if maxTrans < 32 {
		maxTrans = 32
	}
	transEsc = clipEscaped(transEsc, maxTrans)
	return prefix + transEsc + suffix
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
