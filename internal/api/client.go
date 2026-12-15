// Package api is a small client for the Buttondown REST API (https://docs.buttondown.com).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://api.buttondown.com/v1"
	// DefaultVersion pins request/response shapes. See https://docs.buttondown.com/api-versioning.
	DefaultVersion = "2026-11-10"
)

// Client talks to the Buttondown API.
type Client struct {
	BaseURL    string
	Key        string
	Version    string
	UserAgent  string
	HTTP       *http.Client
	MaxRetries int                 // retries on 429/503
	Sleep      func(time.Duration) // overridable for tests
}

// New returns a client with defaults filled in.
func New(key string) *Client {
	return &Client{
		BaseURL:    DefaultBaseURL,
		Key:        key,
		Version:    DefaultVersion,
		UserAgent:  "bdown/0.1",
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		MaxRetries: 3,
		Sleep:      time.Sleep,
	}
}

// Error is a non-2xx API response.
type Error struct {
	Status int
	Method string
	URL    string
	Body   string
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Body)
	var parsed struct {
		Detail any    `json:"detail"`
		Code   string `json:"code"`
	}
	if json.Unmarshal([]byte(msg), &parsed) == nil && parsed.Detail != nil {
		msg = fmt.Sprint(parsed.Detail)
		if parsed.Code != "" {
			msg = parsed.Code + ": " + msg
		}
	}
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.URL, e.Status, msg)
}

// Request describes one API call.
type Request struct {
	Method  string
	Path    string // relative to BaseURL ("/emails") or an absolute URL (pagination "next")
	Query   url.Values
	Body    any
	Headers map[string]string
}

// Do sends the request and decodes a JSON response into out (if non-nil).
func (c *Client) Do(ctx context.Context, r Request, out any) error {
	if c.Key == "" {
		return fmt.Errorf("no API key: set BUTTONDOWN_API_KEY (keys: https://buttondown.com/keys)")
	}
	u := r.Path
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(r.Path, "/")
	}
	if len(r.Query) > 0 {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + r.Query.Encode()
	}

	var payload []byte
	if r.Body != nil {
		b, err := json.Marshal(r.Body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		payload = b
	}

	for attempt := 0; ; attempt++ {
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Token "+c.Key)
		req.Header.Set("Accept", "application/json")
		if c.Version != "" {
			req.Header.Set("X-API-Version", c.Version)
		}
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range r.Headers {
			req.Header.Set(k, v)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < c.MaxRetries {
			c.Sleep(retryDelay(resp.Header.Get("Retry-After"), attempt))
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return &Error{Status: resp.StatusCode, Method: r.Method, URL: redactQuery(u), Body: string(data)}
		}
		if out == nil || len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
		if raw, ok := out.(*json.RawMessage); ok {
			*raw = append((*raw)[:0], data...)
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode %s %s: %w", r.Method, u, err)
		}
		return nil
	}
}

func retryDelay(header string, attempt int) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && s >= 0 && s <= 300 {
		return time.Duration(s) * time.Second
	}
	return time.Duration(1<<attempt) * time.Second
}

func redactQuery(u string) string {
	if i := strings.Index(u, "?"); i >= 0 && len(u) > 200 {
		return u[:i] + "?…"
	}
	return u
}

type page[T any] struct {
	Count   int     `json:"count"`
	Next    *string `json:"next"`
	Results []T     `json:"results"`
}

// List follows pagination until limit items are collected (limit <= 0 means all).
// It returns the items and the total count the API reports.
func List[T any](ctx context.Context, c *Client, path string, q url.Values, limit int) ([]T, int, error) {
	var (
		all   []T
		total int
		r     = Request{Method: http.MethodGet, Path: path, Query: q}
	)
	for {
		var p page[T]
		if err := c.Do(ctx, r, &p); err != nil {
			return nil, 0, err
		}
		total = p.Count
		all = append(all, p.Results...)
		if limit > 0 && len(all) >= limit {
			return all[:limit], total, nil
		}
		if p.Next == nil || *p.Next == "" || len(p.Results) == 0 {
			return all, total, nil
		}
		r = Request{Method: http.MethodGet, Path: *p.Next}
	}
}

// Count returns the total for a list query without fetching every page.
func Count(ctx context.Context, c *Client, path string, q url.Values) (int, error) {
	var p page[json.RawMessage]
	err := c.Do(ctx, Request{Method: http.MethodGet, Path: path, Query: q}, &p)
	return p.Count, err
}
