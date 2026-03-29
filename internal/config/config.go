package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings from environment variables.
type Config struct {
	YandexClientID     string
	YandexClientSecret string
	YandexTokenFile    string

	DiskPollInterval       time.Duration
	DiskLastUploadedLimit  int
	DiskMediaType          string // e.g. "audio" — см. доку API; пусто = без фильтра по media_type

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
		SystemPrompt: getenv("AI_SYSTEM_PROMPT", "Ты помощник. Кратко перескажи суть аудио-транскрипта на русском, 3–7 предложений."),
		UserPromptTmpl: getenv("AI_USER_PROMPT_TEMPLATE",
			"Транскрипт:\n\n{{.Transcript}}\n\nСделай краткое резюме."),
		HTTPTimeout: parseDuration(os.Getenv("HTTP_TIMEOUT"), 60*time.Second),
		RequireAudio: strings.EqualFold(getenv("REQUIRE_AUDIO_ONLY", "true"), "true") ||
			getenv("REQUIRE_AUDIO_ONLY", "true") == "1",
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

	return c, nil
}
