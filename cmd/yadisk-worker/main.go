package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"yadisk-worker/internal/clients/ai"
	"yadisk-worker/internal/clients/stt"
	"yadisk-worker/internal/clients/telegram"
	"yadisk-worker/internal/config"
	"yadisk-worker/internal/pipeline"
	"yadisk-worker/internal/storage"
	"yadisk-worker/internal/yandexdisk"
	"yadisk-worker/internal/yandexid"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	_ = godotenv.Load()

	if len(os.Args) > 1 && os.Args[1] == "oauth-exchange" {
		os.Exit(runOAuthExchange())
	}

	if err := runWorker(); err != nil {
		log.Fatal(err)
	}
}

func runOAuthExchange() int {
	fs := flag.NewFlagSet("oauth-exchange", flag.ExitOnError)
	code := fs.String("code", "", "authorization code из redirect")
	redirect := fs.String("redirect-uri", "", "тот же redirect_uri, что при запросе кода (если использовался)")
	tokenFile := fs.String("token-file", getenvDefault("YANDEX_TOKEN_FILE", "data/yandex_tokens.json"), "куда сохранить токены")
	clientID := fs.String("client-id", os.Getenv("YANDEX_CLIENT_ID"), "")
	clientSecret := fs.String("client-secret", os.Getenv("YANDEX_CLIENT_SECRET"), "")
	_ = fs.Parse(os.Args[2:])

	if strings.TrimSpace(*clientID) == "" || strings.TrimSpace(*clientSecret) == "" {
		log.Println("нужны -client-id и -client-secret или YANDEX_CLIENT_ID / YANDEX_CLIENT_SECRET")
		return 2
	}
	if strings.TrimSpace(*code) == "" {
		log.Println("укажите -code=...")
		log.Println("Два сценария (документация Яндекс ID, oauth.yandex.ru):")
		log.Println("  • Код на экране (7 цифр): в приложении Redirect URI = https://oauth.yandex.ru/verification_code")
		log.Printf("    URL: %s\n", yandexid.AuthorizationURL(*clientID, yandexid.VerificationRedirectURI))
		log.Println("  • Код в URL редиректа (длинная строка): укажите тот же redirect_uri в -redirect-uri= и в настройках OAuth.")
		defRedir := getenvDefault("YANDEX_REDIRECT_URI", "")
		if defRedir != "" {
			log.Printf("    Пример с YANDEX_REDIRECT_URI: %s\n", yandexid.AuthorizationURL(*clientID, defRedir))
		}
		return 2
	}

	o := &yandexid.Client{
		ClientID:     *clientID,
		ClientSecret: *clientSecret,
		HTTP:         &http.Client{Timeout: 45 * time.Second},
	}
	redir := strings.TrimSpace(*redirect)
	if redir == "" {
		redir = strings.TrimSpace(os.Getenv("YANDEX_REDIRECT_URI"))
	}
	tok, err := o.ExchangeCode(strings.TrimSpace(*code), redir)
	if err != nil {
		log.Println(err)
		return 1
	}
	store := yandexid.NewFileStore(*tokenFile)
	if err := store.Save(tok); err != nil {
		log.Println(err)
		return 1
	}
	log.Printf("токены сохранены в %s\n", *tokenFile)
	return 0
}

func getenvDefault(k, def string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	return v
}

func runWorker() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.SQLitePath), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.YandexTokenFile), 0o700); err != nil {
		return err
	}

	st, err := storage.OpenSQLite(cfg.SQLitePath)
	if err != nil {
		return fmt.Errorf("sqlite: %w", err)
	}
	defer st.Close()

	httpDisk := &http.Client{Timeout: cfg.HTTPTimeout}
	httpSTT := &http.Client{Timeout: cfg.STTTimeout}
	httpAI := &http.Client{Timeout: cfg.AITimeout}

	oauthClient := &yandexid.Client{
		ClientID:     cfg.YandexClientID,
		ClientSecret: cfg.YandexClientSecret,
		HTTP:         &http.Client{Timeout: 45 * time.Second},
	}
	tokStore := yandexid.NewFileStore(cfg.YandexTokenFile)
	mgr := &yandexid.Manager{OAuth: oauthClient, Store: tokStore}

	disk := &yandexdisk.Client{HTTP: httpDisk}

	runner := &pipeline.Runner{
		Cfg: cfg,
		Disk: disk,
		GetToken: func(ctx context.Context) (string, error) {
			_ = ctx
			return mgr.AccessToken()
		},
		Store: st,
		STT: &stt.Client{
			URL:     cfg.STTURL,
			Timeout: cfg.STTTimeout,
			HTTP:    httpSTT,
		},
		AI: &ai.Client{
			BaseURL: cfg.AIBaseURL,
			APIKey:  cfg.AIAPIKey,
			Model:   cfg.AIModel,
			Timeout: cfg.AITimeout,
			HTTP:    httpAI,
		},
		Telegram: &telegram.Client{
			BotToken: cfg.TelegramBotToken,
			HTTP:     &http.Client{Timeout: 45 * time.Second},
		},
		Log: log.Default(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("воркер запущен, интервал %s, параллельных обработок за цикл: %d", cfg.DiskPollInterval, cfg.PipelineWorkers)
	return runner.Loop(ctx)
}
