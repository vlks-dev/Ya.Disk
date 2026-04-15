package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// defaultJournalSystemPrompt — роль ассистента для разбора транскриптов звонков в записи журнала.
const defaultJournalSystemPrompt = `Ты ассистент, который помогает вести рабочий журнал по телефонным разговорам.

Тебе дают сырой транскрипт (может быть с ошибками распознавания). Твоя задача:
— кратко зафиксировать суть разговора: тема, ключевые договорённости, цифры, сроки, имена и роли, если они ясны;
— отделить факты от неуверенных фрагментов; при сомнении помечай осторожно («вероятно», «неясно из транскрипта»);
— не выдумывать то, чего нет в тексте;
— писать по-русски, нейтральным деловым тоном, без воды;
— объём: короткая запись для журнала (обычно 5–12 строк или один структурированный абзац): «О чём / итог / следующие шаги» при наличии.

Не воспроизводи весь транскрипт целиком — только сжатая выжимка для последующего поиска и напоминания.`

// Config holds runtime settings from environment variables.
type Config struct {
	YandexClientID     string
	YandexClientSecret string
	YandexTokenFile    string

	DiskPollInterval      time.Duration
	DiskLastUploadedLimit int
	DiskMediaType         string // e.g. "audio" — см. доку API; пусто = без фильтра по media_type

	STTURL     string
	STTTimeout time.Duration

	AIBaseURL string
	AIAPIKey  string
	AIModel   string
	AITimeout time.Duration

	TelegramBotToken        string
	TelegramChatID          string
	TelegramMessageThreadID int // 0 = не передавать

	SQLitePath     string
	MaxFileBytes   int64
	AllowedExts    []string // нижний регистр, с точкой: .mp3
	RequireAudio   bool     // true: mime audio/* или расширение из списка
	SystemPrompt   string
	UserPromptTmpl string // {{.Transcript}}

	HTTPTimeout time.Duration // общий для Disk API (кроме скачивания больших файлов)

	// MinCallDurationSec — обрабатывать только файлы длиннее N секунд (0 = не фильтровать).
	MinCallDurationSec float64
	// MinCallDurationSkipUnknown — если длительность не определена, не обрабатывать файл.
	MinCallDurationSkipUnknown bool

	// PipelineWorkers — параллельная обработка файлов за один цикл (1 = как раньше, по очереди).
	PipelineWorkers int
}

func getenv(key, def string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	return v
}

func mustParseInt(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func mustParseInt64(s string, def int64) int64 {
	if s == "" {
		return def
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func parseFloat64(s string, def float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return def
	}
	return f
}

func parseDuration(s string, def time.Duration) time.Duration {
	if strings.TrimSpace(s) == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return def
	}
	return d
}

// Load reads configuration from environment.
func Load() (*Config, error) {
	c := &Config{
		YandexClientID:     os.Getenv("YANDEX_CLIENT_ID"),
		YandexClientSecret: os.Getenv("YANDEX_CLIENT_SECRET"),
		YandexTokenFile:    getenv("YANDEX_TOKEN_FILE", "data/yandex_tokens.json"),

		DiskPollInterval:      parseDuration(os.Getenv("DISK_POLL_INTERVAL"), 60*time.Second),
		DiskLastUploadedLimit: mustParseInt(os.Getenv("DISK_LAST_UPLOADED_LIMIT"), 20),
		DiskMediaType:         strings.TrimSpace(os.Getenv("DISK_MEDIA_TYPE")),

		STTURL:     strings.TrimSpace(os.Getenv("STT_URL")),
		STTTimeout: parseDuration(os.Getenv("STT_TIMEOUT"), 5*time.Minute),

		AIBaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("AI_BASE_URL")), "/"),
		AIAPIKey:  strings.TrimSpace(os.Getenv("AI_API_KEY")),
		AIModel:   getenv("AI_MODEL", "gpt-4o-mini"),
		AITimeout: parseDuration(os.Getenv("AI_TIMEOUT"), 2*time.Minute),

		TelegramBotToken:        strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramChatID:          strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		TelegramMessageThreadID: mustParseInt(os.Getenv("TELEGRAM_MESSAGE_THREAD_ID"), 0),

		SQLitePath:   getenv("SQLITE_PATH", "data/processed.db"),
		MaxFileBytes: mustParseInt64(os.Getenv("MAX_FILE_BYTES"), 100*1024*1024),
		SystemPrompt: getenv("AI_SYSTEM_PROMPT", defaultJournalSystemPrompt),
		UserPromptTmpl: getenv("AI_USER_PROMPT_TEMPLATE",
			"Транскрипт разговора:\n\n{{.Transcript}}\n\nСделай краткую запись для журнала по инструкции из системного сообщения."),
		HTTPTimeout: parseDuration(os.Getenv("HTTP_TIMEOUT"), 60*time.Second),
		RequireAudio: strings.EqualFold(getenv("REQUIRE_AUDIO_ONLY", "true"), "true") ||
			getenv("REQUIRE_AUDIO_ONLY", "true") == "1",

		MinCallDurationSec: parseFloat64(os.Getenv("MIN_CALL_DURATION_SECONDS"), 8),
		MinCallDurationSkipUnknown: strings.EqualFold(getenv("MIN_CALL_DURATION_SKIP_UNKNOWN", "false"), "true") ||
			getenv("MIN_CALL_DURATION_SKIP_UNKNOWN", "false") == "1",

		PipelineWorkers: mustParseInt(os.Getenv("PIPELINE_WORKERS"), 4),
	}

	extRaw := getenv("ALLOWED_AUDIO_EXTENSIONS", ".mp3,.m4a,.wav,.ogg,.opus,.flac,.aac,.webm")
	for _, p := range strings.Split(extRaw, ",") {
		p = strings.TrimSpace(strings.ToLower(p))
		if p != "" {
			if !strings.HasPrefix(p, ".") {
				p = "." + p
			}
			c.AllowedExts = append(c.AllowedExts, p)
		}
	}

	if c.YandexClientID == "" || c.YandexClientSecret == "" {
		return nil, fmt.Errorf("YANDEX_CLIENT_ID и YANDEX_CLIENT_SECRET обязательны")
	}
	if c.STTURL == "" {
		return nil, fmt.Errorf("STT_URL обязателен")
	}
	if c.AIBaseURL == "" || c.AIAPIKey == "" {
		return nil, fmt.Errorf("AI_BASE_URL и AI_API_KEY обязательны")
	}
	if c.TelegramBotToken == "" || c.TelegramChatID == "" {
		return nil, fmt.Errorf("TELEGRAM_BOT_TOKEN и TELEGRAM_CHAT_ID обязательны")
	}

	if c.PipelineWorkers < 1 {
		c.PipelineWorkers = 1
	}
	if c.PipelineWorkers > 32 {
		c.PipelineWorkers = 32
	}

	return c, nil
}
