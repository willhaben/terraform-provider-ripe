// Package rpki is an HTTP client for the RIPE NCC RPKI Management API.
package rpki

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ProductionURL is the production RPKI Management API endpoint.
	ProductionURL = "https://my.ripe.net/api/rpki"
	// PilotURL is the pilot RPKI Management API endpoint. Use it to test without a change to production data.
	PilotURL = "https://localcert.ripe.net/api/rpki"

	maxAttempts      = 3
	defaultRetryWait = 500 * time.Millisecond
	redacted         = "REDACTED"
	keyHeader        = "ncc-api-authorization"
)

// ErrNoCredentials is returned when the client has no API key. Every endpoint of the API needs the key.
var ErrNoCredentials = errors.New("rpki: no API key: set rpki_api_key in the provider configuration, or set RIPE_RPKI_API_KEY")

// ROA is a Route Origin Authorisation. Its identity is the triple of ASN, Prefix and MaxLength.
type ROA struct {
	// ASN has the form AS64496.
	ASN    string
	Prefix string
	// MaxLength is the maximal length of an announced prefix.
	MaxLength int
	// NumberOfValidsCaused and NumberOfInvalidsCaused are read-only counters that the API sets in a list answer.
	NumberOfValidsCaused   int
	NumberOfInvalidsCaused int
}

// Config holds the client settings. All fields are optional.
type Config struct {
	// BaseURL defaults to ProductionURL.
	BaseURL string
	// APIKey is the key from the LIR Portal.
	APIKey string
	// Version goes into the User-Agent header.
	Version string
	// HTTPClient defaults to a client with a 60 second timeout.
	HTTPClient *http.Client
	// RetryWait is the first backoff delay. It doubles on each retry.
	RetryWait time.Duration
}

// Client talks to the RPKI Management API. It is safe for concurrent use.
type Client struct {
	baseURL   string
	apiKey    string
	userAgent string
	http      *http.Client
	retryWait time.Duration
	// publishMu serialises publish calls, because parallel changes of one account can conflict.
	publishMu sync.Mutex
}

// New builds a client from cfg.
func New(cfg Config) *Client {
	c := &Client{
		baseURL:   strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:    cfg.APIKey,
		http:      cfg.HTTPClient,
		retryWait: cfg.RetryWait,
	}
	if c.baseURL == "" {
		c.baseURL = ProductionURL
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

// HasCredentials reports whether the client has an API key.
func (c *Client) HasCredentials() bool {
	return c.apiKey != ""
}

// List returns all ROAs of the account. It returns ErrNoCredentials when the client has no API key.
func (c *Client) List(ctx context.Context) ([]ROA, error) {
	if !c.HasCredentials() {
		return nil, ErrNoCredentials
	}
	raw, err := c.do(ctx, http.MethodGet, "/roas", nil)
	if err != nil {
		return nil, err
	}
	var wire []wireROA
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, c.redact(fmt.Errorf("rpki: GET /roas: invalid response body: %w", err))
	}
	out := make([]ROA, len(wire))
	for i, w := range wire {
		out[i] = ROA{
			ASN:                    w.ASN,
			Prefix:                 w.Prefix,
			MaxLength:              int(w.MaximalLength),
			NumberOfValidsCaused:   w.Valids,
			NumberOfInvalidsCaused: w.Invalids,
		}
	}
	return out, nil
}

// Publish adds and deletes ROAs in one call. Calls of one client never run in parallel.
// It returns ErrNoCredentials when the client has no API key.
func (c *Client) Publish(ctx context.Context, added, deleted []ROA) error {
	if !c.HasCredentials() {
		return ErrNoCredentials
	}
	body, err := json.Marshal(wirePublish{Added: toWire(added), Deleted: toWire(deleted)})
	if err != nil {
		return err
	}
	c.publishMu.Lock()
	defer c.publishMu.Unlock()
	_, err = c.do(ctx, http.MethodPost, "/roas/publish", body)
	return err
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var lastErr error
	wait := c.retryWait
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		resp, err := c.send(ctx, method, path, body)
		if err != nil {
			lastErr = c.transportError(method, path, err)
			if ctx.Err() != nil {
				return nil, lastErr
			}
		} else {
			raw, retry, err := c.handle(resp, method, path)
			if !retry {
				return raw, err
			}
			lastErr = err
		}
		if attempt == maxAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, c.redact(ctx.Err())
		case <-time.After(wait):
		}
		wait *= 2
	}
	return nil, lastErr
}

func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set(keyHeader, c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.http.Do(req)
}

// handle reads the response. retry is true for 429 and 5xx answers.
func (c *Client) handle(resp *http.Response, method, path string) (raw []byte, retry bool, err error) {
	defer func() { _ = resp.Body.Close() }()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if readErr != nil {
			return nil, false, c.transportError(method, path, readErr)
		}
		return raw, false, nil
	}
	apiErr := &APIError{StatusCode: resp.StatusCode, Method: method, Path: path}
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		apiErr.Message = c.redactString(parsed.Error)
	}
	retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	return nil, retry, apiErr
}

// transportError drops the request URL from net/http errors.
func (c *Client) transportError(method, path string, err error) error {
	if uerr, ok := errors.AsType[*url.Error](err); ok {
		err = uerr.Err
	}
	return c.redact(fmt.Errorf("rpki: %s %s: %w", method, path, err))
}

func (c *Client) redact(err error) error {
	return errors.New(c.redactString(err.Error()))
}

func (c *Client) redactString(s string) string {
	if c.apiKey != "" {
		s = strings.ReplaceAll(s, c.apiKey, redacted)
	}
	return s
}

// APIError is a failed API call.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	// Message is the error text of the API. It can be empty, for example for a 401 answer.
	Message string
}

func (e *APIError) Error() string {
	detail := e.Message
	if detail == "" {
		detail = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("rpki: %s %s: status %d: %s", e.Method, e.Path, e.StatusCode, detail)
}

// wireROA is one ROA in a list answer.
type wireROA struct {
	ASN           string        `json:"asn"`
	Prefix        string        `json:"prefix"`
	MaximalLength maximalLength `json:"maximalLength"`
	Valids        int           `json:"_numberOfValidsCaused,omitempty"`
	Invalids      int           `json:"_numberOfInvalidsCaused,omitempty"`
}

// publishROA is one ROA in a publish request. The API documentation shows maximalLength as a string here.
type publishROA struct {
	ASN           string `json:"asn"`
	Prefix        string `json:"prefix"`
	MaximalLength string `json:"maximalLength"`
}

type wirePublish struct {
	Added   []publishROA `json:"added"`
	Deleted []publishROA `json:"deleted"`
}

func toWire(roas []ROA) []publishROA {
	out := make([]publishROA, len(roas))
	for i, r := range roas {
		out[i] = publishROA{ASN: r.ASN, Prefix: r.Prefix, MaximalLength: strconv.Itoa(r.MaxLength)}
	}
	return out
}

// maximalLength reads a number or a quoted number, because the API documentation shows both.
type maximalLength int

func (m *maximalLength) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("invalid maximalLength %q", s)
	}
	*m = maximalLength(n)
	return nil
}
