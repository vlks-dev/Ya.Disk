package yandexdisk

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const apiBase = "https://cloud-api.yandex.net/v1"

// Resource — метаданные файла из API Диска (подмножество полей).
type Resource struct {
	Path       string `json:"path"`
	Type       string `json:"type"` // file | dir
	Name       string `json:"name"`
	ResourceID string `json:"resource_id"`
	Revision   int64  `json:"revision"`
	MimeType   string `json:"mime_type"`
	Size       int64  `json:"size"`
}

// Client вызывает REST API Диска с OAuth.
type Client struct {
	HTTP        *http.Client
	AccessToken string // выставляется снаружи перед каждым запросом или через транспорт
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) authHeader() string {
	return "OAuth " + c.AccessToken
}

// LastUploaded возвращает недавно загруженные ресурсы.
// mediaType: например "audio" — см. документацию; пустая строка = параметр не передаётся.
func (c *Client) LastUploaded(limit int, mediaType string) ([]Resource, error) {
	if limit <= 0 {
		limit = 20
	}
	u, err := url.Parse(apiBase + "/disk/resources/last-uploaded")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("limit", strconv.Itoa(limit))
	if strings.TrimSpace(mediaType) != "" {
		q.Set("media_type", mediaType)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Accept", "application/json")

	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("last-uploaded %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return parseLastUploaded(body)
}

func parseLastUploaded(body []byte) ([]Resource, error) {
	var top struct {
		Items []Resource `json:"items"`
	}
	if err := json.Unmarshal(body, &top); err == nil && len(top.Items) > 0 {
		return top.Items, nil
	}
	var emb struct {
		Embedded struct {
			Items []Resource `json:"items"`
		} `json:"_embedded"`
	}
	if err := json.Unmarshal(body, &emb); err == nil && len(emb.Embedded.Items) > 0 {
		return emb.Embedded.Items, nil
	}
	// единичный объект без списка
	var single Resource
	if err := json.Unmarshal(body, &single); err == nil && single.Path != "" {
		return []Resource{single}, nil
	}
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, err
	}
	return top.Items, nil
}

// DownloadHref возвращает временную ссылку на скачивание файла.
func (c *Client) DownloadHref(diskPath string) (string, error) {
	u, err := url.Parse(apiBase + "/disk/resources/download")
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("path", diskPath)
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", c.authHeader())
	req.Header.Set("Accept", "application/json")

	resp, err := c.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("resources/download %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var out struct {
		Href string `json:"href"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.Href == "" {
		return "", fmt.Errorf("пустой href в ответе download")
	}
	return out.Href, nil
}

// DownloadFile скачивает содержимое по href во writer.
func (c *Client) DownloadFile(href string, w io.Writer) error {
	req, err := http.NewRequest(http.MethodGet, href, nil)
	if err != nil {
		return err
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return fmt.Errorf("download %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	_, err = io.Copy(w, resp.Body)
	return err
}
