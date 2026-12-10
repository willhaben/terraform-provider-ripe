// Package ripe is an HTTP client for the RIPE Database REST API.
package ripe

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// ProductionURL is the RIPE Database production REST endpoint.
	ProductionURL = "https://rest.db.ripe.net"
	// TestURL is the RIPE Database TEST REST endpoint.
	TestURL = "https://rest-test.db.ripe.net"

	maxAttempts      = 3
	defaultRetryWait = 500 * time.Millisecond
	redacted         = "REDACTED"
)

// Config holds the client settings. All fields are optional.
type Config struct {
	// BaseURL defaults to ProductionURL.
	BaseURL string
	// Source defaults to "RIPE".
	Source string
	// APIKey is the Base64 API key for HTTP Basic auth.
	APIKey string
	// Passwords are maintainer passwords, sent as password query parameters.
	Passwords []string
	// Version goes into the User-Agent header.
	Version string
	// HTTPClient defaults to a client with a 60 second timeout.
	HTTPClient *http.Client
	// RetryWait is the first backoff delay. It doubles on each retry.
	RetryWait time.Duration
}

// Client talks to the RIPE Database. It is safe for concurrent use.
type Client struct {
	baseURL   string
	source    string
	apiKey    string
	passwords []string
	userAgent string
	http      *http.Client
	retryWait time.Duration
}

// New builds a client from cfg.
func New(cfg Config) *Client {
	c := &Client{
		baseURL:   strings.TrimRight(cfg.BaseURL, "/"),
		source:    cfg.Source,
		apiKey:    cfg.APIKey,
		passwords: append([]string(nil), cfg.Passwords...),
		http:      cfg.HTTPClient,
		retryWait: cfg.RetryWait,
	}
	if c.baseURL == "" {
		c.baseURL = ProductionURL
	}
	if c.source == "" {
		c.source = "RIPE"
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 60 * time.Second}
	}
	if c.retryWait <= 0 {
		c.retryWait = defaultRetryWait
	}
	version := cfg.Version
	if version == "" {
		version = "dev"
	}
	c.userAgent = "terraform-provider-ripe/" + version
	return c
}

// Get reads one object, unfiltered. An empty source means the client source. It returns ErrNotFound for a 404 answer.
func (c *Client) Get(ctx context.Context, source, objType, key string) (*Object, error) {
	return c.do(ctx, http.MethodGet, c.sourceOr(source), objType, key, "unfiltered", nil)
}

// Create writes a new object. The URL and the body both use obj.Source, which defaults to the client source.
// It returns ErrNoCredentials when the client has no credentials.
func (c *Client) Create(ctx context.Context, obj Object) (*Object, error) {
	if !c.HasCredentials() {
		return nil, ErrNoCredentials
	}
	source := c.sourceOr(obj.Source)
	body, err := c.encode(source, obj)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, source, obj.Type, "", "", body)
}

// Update replaces the object that has the given primary key. The URL and the body both use obj.Source,
// which defaults to the client source. It returns ErrNoCredentials when the client has no credentials.
func (c *Client) Update(ctx context.Context, key string, obj Object) (*Object, error) {
	if !c.HasCredentials() {
		return nil, ErrNoCredentials
	}
	source := c.sourceOr(obj.Source)
	body, err := c.encode(source, obj)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPut, source, obj.Type, key, "", body)
}

// Delete removes the object that has the given primary key. An empty source means the client source.
// It returns the warnings of the answer, and ErrNoCredentials when the client has no credentials.
func (c *Client) Delete(ctx context.Context, source, objType, key, reason string) ([]Message, error) {
	if !c.HasCredentials() {
		return nil, ErrNoCredentials
	}
	extra := url.Values{"reason": {reason}}.Encode()
	obj, err := c.do(ctx, http.MethodDelete, c.sourceOr(source), objType, key, extra, nil)
	if err != nil {
		return nil, err
	}
	return obj.Warnings, nil
}

// HasCredentials reports whether the client has an API key or a maintainer password.
func (c *Client) HasCredentials() bool {
	return c.apiKey != "" || len(c.passwords) > 0
}

func (c *Client) sourceOr(source string) string {
	if source == "" {
		return c.source
	}
	return source
}

func (c *Client) encode(source string, obj Object) ([]byte, error) {
	var body wireRequest
	body.Objects.Object = []wireObject{{
		Source:     wireSource{ID: source},
		Attributes: wireAttrs{Attribute: toWireAttrs(obj.Attributes)},
	}}
	return json.Marshal(body)
}

// endpoint returns the full URL and the path without query, for error messages.
func (c *Client) endpoint(source, objType, key string) (string, string) {
	path := "/" + url.PathEscape(source) + "/" + url.PathEscape(objType)
	if key != "" {
		path += "/" + url.PathEscape(key)
	}
	return c.baseURL + path, path
}

func (c *Client) query(extra string) string {
	parts := []string{}
	if extra != "" {
		parts = append(parts, extra)
	}
	for _, p := range c.passwords {
		parts = append(parts, "password="+url.QueryEscape(p))
	}
	return strings.Join(parts, "&")
}

func (c *Client) do(ctx context.Context, method, source, objType, key, extraQuery string, body []byte) (*Object, error) {
	if objType == "" {
		return nil, errors.New("ripe: object type is empty")
	}
	if method != http.MethodPost && key == "" {
		return nil, errors.New("ripe: object key is empty")
	}
	target, path := c.endpoint(source, objType, key)
	if q := c.query(extraQuery); q != "" {
		target += "?" + q
	}

	var lastErr error
	wait := c.retryWait
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		resp, err := c.send(ctx, method, target, body)
		if err != nil {
			lastErr = c.transportError(method, path, err)
			if ctx.Err() != nil {
				return nil, lastErr
			}
			if method == http.MethodPost {
				// RIPE can finish a create after the connection breaks, and a second POST would fail with 409.
				return nil, mayExist(lastErr)
			}
		} else {
			obj, retry, err := c.handle(resp, method, path)
			if !retry {
				return obj, err
			}
			if apiErr, ok := errors.AsType[*APIError](err); ok && method == http.MethodPost && apiErr.StatusCode != http.StatusTooManyRequests {
				// A 5xx answer does not prove that RIPE did not create the object.
				return nil, mayExist(err)
			}
			lastErr = err
		}
		if attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, c.redact(ctx.Err().Error())
		case <-time.After(wait):
		}
		wait *= 2
	}
	return nil, lastErr
}

// mayExist adds to the error of a create that the object can exist in RIPE.
func mayExist(err error) error {
	return fmt.Errorf("%w. The object may exist in RIPE, because RIPE can finish a create after the call fails. Check the object in RIPE. If it exists, import it into the state", err)
}

func (c *Client) send(ctx context.Context, method, target string, body []byte) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Basic "+c.apiKey)
	}
	return c.http.Do(req)
}

// handle reads the response. retry is true for 429 and 5xx answers.
func (c *Client) handle(resp *http.Response, method, path string) (obj *Object, retry bool, err error) {
	defer func() { _ = resp.Body.Close() }()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	var parsed wireBody
	parseErr := json.Unmarshal(raw, &parsed)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if readErr != nil {
			return nil, false, c.transportError(method, path, readErr)
		}
		var warnings []Message
		if parseErr == nil {
			warnings = c.redactMessages(messagesOf(&parsed, "Warning"))
		}
		if method == http.MethodDelete {
			return &Object{Warnings: warnings}, false, nil
		}
		if parseErr != nil {
			return nil, false, c.redact(fmt.Sprintf("ripe: %s %s: invalid response body: %v", method, path, parseErr))
		}
		if len(parsed.Objects.Object) == 0 {
			return nil, false, fmt.Errorf("ripe: %s %s: response has no object", method, path)
		}
		obj := decode(parsed.Objects.Object[0])
		obj.Warnings = warnings
		return obj, false, nil
	}

	apiErr := &APIError{StatusCode: resp.StatusCode, Method: method, Path: path}
	if parseErr == nil {
		apiErr.Messages = errorMessages(&parsed)
	}
	c.redactMessages(apiErr.Messages)
	retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	return nil, retry, apiErr
}

func decode(w wireObject) *Object {
	obj := &Object{
		Type:       w.Type,
		Source:     w.Source.ID,
		Attributes: fromWireAttrs(w.Attributes.Attribute),
	}
	if w.PrimaryKey != nil {
		obj.PrimaryKey = fromWireAttrs(w.PrimaryKey.Attribute)
	}
	return obj
}

// transportError drops the request URL from net/http errors, because it can hold passwords.
func (c *Client) transportError(method, path string, err error) error {
	if uerr, ok := errors.AsType[*url.Error](err); ok {
		err = uerr.Err
	}
	return c.redact(fmt.Sprintf("ripe: %s %s: %v", method, path, err))
}

// redactMessages removes credentials from the message texts, in place.
func (c *Client) redactMessages(msgs []Message) []Message {
	for i := range msgs {
		msgs[i].Text = c.redactString(msgs[i].Text)
	}
	return msgs
}

func (c *Client) redact(s string) error {
	return errors.New(c.redactString(s))
}

func (c *Client) redactString(s string) string {
	for _, p := range c.passwords {
		if p != "" {
			s = strings.ReplaceAll(s, p, redacted)
			s = strings.ReplaceAll(s, url.QueryEscape(p), redacted)
		}
	}
	if c.apiKey != "" {
		s = strings.ReplaceAll(s, c.apiKey, redacted)
	}
	return s
}
