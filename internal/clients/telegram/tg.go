package telegram

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Client вызывает Telegram Bot API sendMessage.
type Client struct {
	BotToken        string
	HTTP            *http.Client
	DefaultThreadID int // 0 = не добавлять
}

type sendMessagePayload struct {
	ChatID          string `json:"chat_id"`
	Text            string `json:"text"`
	ParseMode       string `json:"parse_mode,omitempty"`
	MessageThreadID int    `json:"message_thread_id,omitempty"`
}

// SendMessage отправляет текст в чат.
func (c *Client) SendMessage(chatID, text string, messageThreadID int) error {
	if strings.TrimSpace(c.BotToken) == "" {
		return fmt.Errorf("пустой TELEGRAM_BOT_TOKEN")
	}
	api := "https://api.telegram.org/bot" + c.BotToken + "/sendMessage"

	payload := sendMessagePayload{
		ChatID: chatID,
		Text:   text,
	}
	if messageThreadID != 0 {
		payload.MessageThreadID = messageThreadID
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}

	req, err := http.NewRequest(http.MethodPost, api, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var wrap struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil
	}
	if !wrap.OK {
		return fmt.Errorf("telegram: %s", wrap.Description)
	}
	return nil
}

// SendMessageHTML отправляет сообщение с parse_mode=HTML (blockquote, b и т.д.).
// Текст должен быть уже экранирован под HTML (например html.EscapeString для пользовательского содержимого).
func (c *Client) SendMessageHTML(chatID, html string, messageThreadID int) error {
	if strings.TrimSpace(c.BotToken) == "" {
		return fmt.Errorf("пустой TELEGRAM_BOT_TOKEN")
	}
	api := "https://api.telegram.org/bot" + c.BotToken + "/sendMessage"

	payload := sendMessagePayload{
		ChatID:    chatID,
		Text:      html,
		ParseMode: "HTML",
	}
	if messageThreadID != 0 {
		payload.MessageThreadID = messageThreadID
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}

	req, err := http.NewRequest(http.MethodPost, api, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var wrap struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil
	}
	if !wrap.OK {
		return fmt.Errorf("telegram: %s", wrap.Description)
	}
	return nil
}

// ParseChatID оставляет строкой (для @username или -100…).
func ParseChatID(s string) string {
	return strings.TrimSpace(s)
}

// ParseThreadID парсит опциональный числовой thread id.
func ParseThreadID(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	return strconv.Atoi(s)
}
