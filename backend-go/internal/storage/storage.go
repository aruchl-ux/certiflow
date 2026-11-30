// Package storage is a minimal Supabase Storage REST client (service role).
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type Client struct {
	base string // https://<ref>.supabase.co/storage/v1
	key  string
	hc   *http.Client
}

type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string { return fmt.Sprintf("storage: HTTP %d: %s", e.Status, e.Body) }

func New(supabaseURL, serviceRoleKey string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(supabaseURL, "/") + "/storage/v1", key: serviceRoleKey, hc: hc}
}

func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte, extra map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("apikey", c.key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("storage: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return b, &Error{Status: resp.StatusCode, Body: string(b)}
	}
	return b, nil
}

func jsonBody(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// escapePath escapes each "/"-separated segment of an object name, keeping the
// slashes literal, so nested names address the same object as supabase-js does.
func escapePath(name string) string {
	segs := strings.Split(name, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

// EnsureBucket creates a private bucket. It returns nil if the bucket already exists.
func (c *Client) EnsureBucket(ctx context.Context, bucket string) error {
	_, err := c.do(ctx, http.MethodPost, "/bucket", "application/json",
		jsonBody(map[string]any{"id": bucket, "name": bucket, "public": false}), nil)
	if se, ok := err.(*Error); ok && strings.Contains(strings.ToLower(se.Body), "already exists") {
		return nil
	}
	return err
}

func (c *Client) Upload(ctx context.Context, bucket, name, contentType string, data []byte) error {
	_, err := c.do(ctx, http.MethodPost, "/object/"+bucket+"/"+escapePath(name), contentType, data,
		map[string]string{"x-upsert": "true"})
	return err
}

// SignedURL returns an absolute URL, built like supabase-js: base + response.signedURL.
func (c *Client) SignedURL(ctx context.Context, bucket, name string, expiresIn int) (string, error) {
	b, err := c.do(ctx, http.MethodPost, "/object/sign/"+bucket+"/"+escapePath(name), "application/json",
		jsonBody(map[string]int{"expiresIn": expiresIn}), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		SignedURL string `json:"signedURL"`
	}
	// The body is omitted from the error: it can contain a signed token.
	if err := json.Unmarshal(b, &out); err != nil || out.SignedURL == "" {
		return "", fmt.Errorf("storage: bad sign response (%d bytes)", len(b))
	}
	return c.base + out.SignedURL, nil
}

func (c *Client) Remove(ctx context.Context, bucket string, names ...string) error {
	_, err := c.do(ctx, http.MethodDelete, "/object/"+bucket, "application/json",
		jsonBody(map[string][]string{"prefixes": names}), nil)
	return err
}
