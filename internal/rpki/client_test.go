package rpki

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testKey = "s3cr3t-key"

func newTestClient(t *testing.T, h http.HandlerFunc, key string) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(Config{BaseURL: srv.URL, APIKey: key, Version: "test", RetryWait: time.Millisecond})
}

func TestListDecodesRoas(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/roas" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("ncc-api-authorization"); got != testKey {
			t.Errorf("key header = %q", got)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("the key must not go into the query: %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("User-Agent"); got != "terraform-provider-ripe/test" {
			t.Errorf("user agent = %q", got)
		}
		_, _ = io.WriteString(w, `[{"asn":"AS64496","prefix":"192.0.2.0/24","maximalLength":24,"_numberOfValidsCaused":3,"_numberOfInvalidsCaused":1},{"asn":"AS64496","prefix":"2001:db8::/32","maximalLength":"48"}]`)
	}, testKey)
	roas, err := c.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []ROA{
		{ASN: "AS64496", Prefix: "192.0.2.0/24", MaxLength: 24, NumberOfValidsCaused: 3, NumberOfInvalidsCaused: 1},
		{ASN: "AS64496", Prefix: "2001:db8::/32", MaxLength: 48},
	}
	if len(roas) != 2 || roas[0] != want[0] || roas[1] != want[1] {
		t.Errorf("roas = %+v", roas)
	}
}

func TestPublishBody(t *testing.T) {
	c := newTestClient(t, func(_ http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/roas/publish" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var got map[string][]map[string]string
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("body %s: %v", body, err)
		}
		if len(got["added"]) != 1 || got["added"][0]["asn"] != "AS64496" || got["added"][0]["prefix"] != "192.0.2.0/24" || got["added"][0]["maximalLength"] != "24" {
			t.Errorf("added = %v", got["added"])
		}
		if got["deleted"] == nil || len(got["deleted"]) != 0 {
			t.Errorf("deleted must be an empty list: %s", body)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type = %q", ct)
		}
	}, testKey)
	if err := c.Publish(t.Context(), []ROA{{ASN: "AS64496", Prefix: "192.0.2.0/24", MaxLength: 24}}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNoCredentials(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the client must not send a request without a key")
	}, "")
	if _, err := c.List(t.Context()); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("List error = %v", err)
	}
	if err := c.Publish(t.Context(), nil, nil); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("Publish error = %v", err)
	}
	for _, name := range []string{"rpki_api_key", "RIPE_RPKI_API_KEY"} {
		if !strings.Contains(ErrNoCredentials.Error(), name) {
			t.Errorf("the error text must name %s", name)
		}
	}
}

func TestErrorFormats(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"forbidden", 403, `{"error":"You are not a holder of the prefix 192.0.2.0/24"}`, "You are not a holder of the prefix 192.0.2.0/24"},
		{"bad request", 400, `{"error":"Invalid Json"}`, "Invalid Json"},
		{"unauthorized empty body", 401, ``, "Unauthorized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}, testKey)
			err := c.Publish(t.Context(), nil, nil)
			apiErr, ok := errors.AsType[*APIError](err)
			if !ok || apiErr.StatusCode != tc.status || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestRetryOn503ThenSuccess(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}, testKey)
	if _, err := c.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestNoRetryOn4xx(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}, testKey)
	if _, err := c.List(t.Context()); err == nil {
		t.Fatal("want an error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestKeyRedactedInErrors(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"bad key `+testKey+`"}`)
	}, testKey)
	_, err := c.List(t.Context())
	if err == nil || strings.Contains(err.Error(), testKey) || !strings.Contains(err.Error(), "REDACTED") {
		t.Errorf("error = %v", err)
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c = New(Config{BaseURL: srv.URL, APIKey: testKey, RetryWait: time.Millisecond})
	_, err = c.List(t.Context())
	if err == nil || strings.Contains(err.Error(), srv.URL) {
		t.Errorf("transport error must not hold the URL: %v", err)
	}
}

func TestPublishIsSerialised(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		n := inFlight.Add(1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		inFlight.Add(-1)
	}, testKey)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := c.Publish(t.Context(), []ROA{{ASN: "AS64496", Prefix: "192.0.2.0/24", MaxLength: 24}}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if maxInFlight.Load() != 1 {
		t.Errorf("max parallel publish calls = %d", maxInFlight.Load())
	}
}
