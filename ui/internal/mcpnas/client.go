// Package mcpnas exposes the FreeBSDLeNAS /api/v1 as a curated MCP server.
// Il ne contient aucune logique métier : chaque outil appelle l'API HTTP, comme
// l'UI. Le plan S3/Garage est volontairement hors périmètre.
package mcpnas

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

const apiPrefix = "/api/v1"

// Client est un client HTTP minimal de l'API d'administration.
type Client struct {
	baseURL  string
	password string
	http     *http.Client
	loginMu  sync.Mutex
}

func NewClient(baseURL, password string, insecure bool) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("URL NAS invalide: %q", baseURL)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{}
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	return &Client{
		baseURL:  baseURL,
		password: password,
		http: &http.Client{
			Jar:       jar,
			Transport: tr,
			Timeout:   90 * time.Second,
		},
	}, nil
}

func (c *Client) SetTimeout(d time.Duration) {
	if d > 0 {
		c.http.Timeout = d
	}
}

func (c *Client) Login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	body, _ := json.Marshal(map[string]string{"password": c.password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+apiPrefix+"/login", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("connexion au NAS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return responseError(resp)
	}
	return nil
}

// Do exécute une requête API et retourne le JSON décodé. Sur 401, une seule
// reconnexion est tentée (la session admin est en mémoire et peut expirer).
func (c *Client) Do(ctx context.Context, method, path string, body any) (any, error) {
	if c.password == "" {
		return nil, fmt.Errorf("mot de passe admin absent (NAS_PASSWORD ou --password)")
	}
	data, err := c.request(ctx, method, path, body)
	if err == nil {
		return data, nil
	}
	if !isUnauthorized(err) {
		return nil, err
	}
	if loginErr := c.Login(ctx); loginErr != nil {
		return nil, loginErr
	}
	return c.request(ctx, method, path, body)
}

func (c *Client) request(ctx context.Context, method, path string, body any) (any, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	full := path
	if !strings.HasPrefix(full, apiPrefix+"/") && full != apiPrefix {
		if !strings.HasPrefix(full, "/") {
			full = "/" + full
		}
		full = apiPrefix + full
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+full, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requête %s %s: %w", method, full, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errUnauthorized
	}
	if resp.StatusCode >= 400 {
		return nil, responseError(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{"ok": true}, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("réponse JSON invalide: %w", err)
	}
	return out, nil
}

type unauthorizedError struct{}

func (unauthorizedError) Error() string { return "session expirée" }

var errUnauthorized error = unauthorizedError{}

func isUnauthorized(err error) bool { return err == errUnauthorized }

func responseError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &payload) == nil && payload.Error != "" {
		return fmt.Errorf("%s (HTTP %d)", payload.Error, resp.StatusCode)
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
}

func (c *Client) Get(ctx context.Context, path string) (any, error) {
	return c.Do(ctx, http.MethodGet, path, nil)
}

func (c *Client) Post(ctx context.Context, path string, body any) (any, error) {
	return c.Do(ctx, http.MethodPost, path, body)
}

func (c *Client) Put(ctx context.Context, path string, body any) (any, error) {
	return c.Do(ctx, http.MethodPut, path, body)
}

func escape(s string) string { return url.PathEscape(s) }

func query(path string, values url.Values) string {
	if len(values) == 0 {
		return path
	}
	return path + "?" + values.Encode()
}
