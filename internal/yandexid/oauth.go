package yandexid

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Официальная документация: https://yandex.ru/dev/id/doc/ru/ — хост oauth.yandex.ru (не .com).
const (
	oauthHost           = "https://oauth.yandex.ru"
	tokenEndpoint       = oauthHost + "/token"
	authorizeEndpoint   = oauthHost + "/authorize"
	// VerificationRedirectURI — Redirect URI для сценария «код на экране» (консольные приложения).
	// В настройках приложения должен быть указан этот же адрес.
	// https://yandex.ru/dev/id/doc/ru/codes/screen-code
	VerificationRedirectURI = "https://oauth.yandex.ru/verification_code"
)

var sevenDigitCode = regexp.MustCompile(`^\d{7}$`)

// Client выполняет обмен кода и обновление refresh-токена.
type Client struct {
	ClientID     string
	ClientSecret string
	HTTP         *http.Client
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// AuthorizationURL возвращает URL для браузера (response_type=code).
func AuthorizationURL(clientID, redirectURI string) string {
	v := url.Values{}
	v.Set("response_type", "code")
	v.Set("client_id", clientID)
	if redirectURI != "" {
		v.Set("redirect_uri", redirectURI)
	}
	return authorizeEndpoint + "?" + v.Encode()
}

// ExchangeCode обменивает authorization code на токены (первичная выдача).
// redirectURI должен совпадать с тем, что был в запросе /authorize (для длинного кода из URL редиректа).
// Для 7-значного кода со страницы verification redirectURI можно не передавать — подставится VerificationRedirectURI.
func (c *Client) ExchangeCode(code, redirectURI string) (*Tokens, error) {
	code = strings.TrimSpace(code)
	redirectURI = strings.TrimSpace(redirectURI)
	if code == "" {
		return nil, fmt.Errorf("пустой code")
	}
	if sevenDigitCode.MatchString(code) {
		if redirectURI == "" {
			redirectURI = VerificationRedirectURI
		}
	} else if redirectURI == "" {
		return nil, fmt.Errorf("для кода из URL редиректа укажите redirect_uri (флаг -redirect-uri или YANDEX_REDIRECT_URI); он должен совпадать с параметром /authorize и с Redirect URI в кабинете OAuth")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	if redirectURI != "" {
		form.Set("redirect_uri", redirectURI)
	}
	return c.postToken(form)
}

// Refresh обновляет access_token по refresh_token; при ротации сохраняет новый refresh.
func (c *Client) Refresh(refreshToken string) (*Tokens, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	return c.postToken(form)
}

type tokenJSON struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

func (c *Client) postToken(form url.Values) (*Tokens, error) {
	req, err := http.NewRequest(http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// Документация: client_id:client_secret можно передать в Authorization: Basic;
	// при наличии заголовка поля client_id и client_secret в теле игнорируются.
	if c.ClientID != "" && c.ClientSecret != "" {
		raw := c.ClientID + ":" + c.ClientSecret
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(raw)))
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("oauth token: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var tj tokenJSON
	if err := json.Unmarshal(body, &tj); err != nil {
		return nil, fmt.Errorf("oauth token json: %w", err)
	}
	if tj.AccessToken == "" {
		return nil, fmt.Errorf("oauth: пустой access_token")
	}
	out := &Tokens{
		AccessToken: tj.AccessToken,
		TokenType:   tj.TokenType,
	}
	if tj.RefreshToken != "" {
		out.RefreshToken = tj.RefreshToken
	}
	if tj.ExpiresIn > 0 {
		out.ExpiresAt = time.Now().UTC().Add(time.Duration(tj.ExpiresIn) * time.Second)
	} else {
		out.ExpiresAt = time.Now().UTC().Add(1 * time.Hour)
	}
	return out, nil
}

// Manager держит актуальный access token и при необходимости refresh.
type Manager struct {
	OAuth *Client
	Store *FileStore
	// Skew не обновлять access в последние Skew до истечения
	Skew time.Duration
}

// AccessToken возвращает валидный OAuth access token (с refresh при необходимости).
func (m *Manager) AccessToken() (string, error) {
	if m.Skew == 0 {
		m.Skew = 2 * time.Minute
	}
	tok, err := m.Store.Load()
	if err != nil {
		return "", fmt.Errorf("токены: прочитайте файл или выполните oauth-exchange: %w", err)
	}
	now := time.Now().UTC()
	needRefresh := tok.AccessToken == "" ||
		tok.RefreshToken == "" ||
		(!tok.ExpiresAt.IsZero() && now.After(tok.ExpiresAt.Add(-m.Skew)))

	if !needRefresh {
		return tok.AccessToken, nil
	}

	newTok, err := m.OAuth.Refresh(tok.RefreshToken)
	if err != nil {
		return "", err
	}
	merged := mergeTokens(tok, newTok)
	if err := m.Store.Save(merged); err != nil {
		return "", err
	}
	return merged.AccessToken, nil
}

func mergeTokens(old, fresh *Tokens) *Tokens {
	out := *old
	out.AccessToken = fresh.AccessToken
	out.ExpiresAt = fresh.ExpiresAt
	if fresh.RefreshToken != "" {
		out.RefreshToken = fresh.RefreshToken
	}
	if fresh.TokenType != "" {
		out.TokenType = fresh.TokenType
	}
	return &out
}
