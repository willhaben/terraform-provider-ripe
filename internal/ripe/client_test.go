package ripe

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const okBody = `{"objects":{"object":[{"type":"aut-num","source":{"id":"TEST"},
"primary-key":{"attribute":[{"name":"aut-num","value":"AS64500"}]},
"attributes":{"attribute":[
{"name":"aut-num","value":"AS64500"},
{"name":"remarks","value":"hello","comment":"c1","link":{"type":"locator","href":"x"}}]}}]}}`

func newTestClient(t *testing.T, h http.HandlerFunc, mod func(*Config)) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cfg := Config{BaseURL: srv.URL, Source: "TEST", Version: "1.2.3", RetryWait: time.Millisecond}
	if mod != nil {
		mod(&cfg)
	}
	return New(cfg)
}

// withKey gives the client a credential, because write calls need one.
func withKey(cfg *Config) { cfg.APIKey = "QUJD" }

func TestGet(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/TEST/aut-num/AS64500" || r.URL.RawQuery != "unfiltered" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "terraform-provider-ripe/1.2.3" {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want empty", got)
		}
		_, _ = io.WriteString(w, okBody)
	}, nil)

	obj, err := c.Get(t.Context(), "", "aut-num", "AS64500")
	if err != nil {
		t.Fatal(err)
	}
	if obj.Type != "aut-num" || obj.Source != "TEST" {
		t.Errorf("type/source = %q/%q", obj.Type, obj.Source)
	}
	if len(obj.PrimaryKey) != 1 || obj.PrimaryKey[0].Value != "AS64500" {
		t.Errorf("primary key = %+v", obj.PrimaryKey)
	}
	want := []Attribute{{Name: "aut-num", Value: "AS64500"}, {Name: "remarks", Value: "hello", Comment: "c1"}}
	if len(obj.Attributes) != 2 || obj.Attributes[0] != want[0] || obj.Attributes[1] != want[1] {
		t.Errorf("attributes = %+v", obj.Attributes)
	}
}

func TestCreateBodyShape(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/TEST/aut-num" || r.URL.RawQuery != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		want := `{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[` +
			`{"name":"aut-num","value":"AS64500"},{"name":"remarks","value":"hi","comment":"why"}]}}]}}`
		if string(raw) != want {
			t.Errorf("body = %s\nwant   %s", raw, want)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, okBody)
	}, withKey)

	obj, err := c.Create(t.Context(), Object{
		Type: "aut-num",
		Attributes: []Attribute{
			{Name: "aut-num", Value: "AS64500"},
			{Name: "remarks", Value: "hi", Comment: "why"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if obj.PrimaryKey[0].Value != "AS64500" {
		t.Errorf("primary key = %+v", obj.PrimaryKey)
	}
}

func TestCreateExplicitSource(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body wireRequest
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Error(err)
		}
		if got := body.Objects.Object[0].Source.ID; got != "OTHER" {
			t.Errorf("source = %q", got)
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	if _, err := c.Create(t.Context(), Object{Type: "aut-num", Source: "OTHER"}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdate(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/TEST/as-set/AS-FOO" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	if _, err := c.Update(t.Context(), "AS-FOO", Object{Type: "as-set"}); err != nil {
		t.Fatal(err)
	}
}

func TestDelete(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/TEST/aut-num/AS64500" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		}
		if got := r.URL.Query().Get("reason"); got != "no longer & needed" {
			t.Errorf("reason = %q", got)
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	if _, err := c.Delete(t.Context(), "", "aut-num", "AS64500", "no longer & needed"); err != nil {
		t.Fatal(err)
	}
}

func TestAPIKeyHeader(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Basic QUJDOjEyMw==" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = io.WriteString(w, okBody)
	}, func(cfg *Config) { cfg.APIKey = "QUJDOjEyMw==" })
	if _, err := c.Get(t.Context(), "", "aut-num", "AS64500"); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordQueryParams(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got := r.URL.Query()["password"]
		if len(got) != 2 || got[0] != "s3cr&t" || got[1] != "other pw" {
			t.Errorf("passwords = %q", got)
		}
		if r.Method == http.MethodDelete && r.URL.Query().Get("reason") != "bye" {
			t.Errorf("reason lost: %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, okBody)
	}, func(cfg *Config) { cfg.Passwords = []string{"s3cr&t", "other pw"} })

	ctx := t.Context()
	if _, err := c.Create(ctx, Object{Type: "aut-num"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, "", "aut-num", "AS64500", "bye"); err != nil {
		t.Fatal(err)
	}
}

func TestPathEscaping(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/TEST/route/192.0.2.0%2F24AS64500" {
			t.Errorf("escaped path = %q", got)
		}
		if got := r.URL.Path; got != "/TEST/route/192.0.2.0/24AS64500" {
			t.Errorf("decoded path = %q", got)
		}
		_, _ = io.WriteString(w, okBody)
	}, nil)
	if _, err := c.Get(t.Context(), "", "route", "192.0.2.0/24AS64500"); err != nil {
		t.Fatal(err)
	}
}

func TestNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[{"severity":"Error","text":"ERROR:101: no such entry found"}]}}`)
	}, nil)
	_, err := c.Get(t.Context(), "", "aut-num", "AS1")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if apiErr, ok := errors.AsType[*APIError](err); !ok || apiErr.StatusCode != 404 {
		t.Errorf("err = %#v", err)
	}
}

func TestErrorMessageFormatting(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[
{"severity":"Error","text":"Mandatory attribute \"%s\" is missing in object \"%s\"","args":[{"value":"mnt-by"},{"value":"aut-num"}]},
{"severity":"Warning","text":"Warning only %s","args":[{"value":"x"}]},
{"severity":"Error","text":"100%% sure about %s","args":[{"value":"this"}]}]}}`)
	}, withKey)
	_, err := c.Create(t.Context(), Object{Type: "aut-num"})
	if err == nil {
		t.Fatal("want error")
	}
	msg := err.Error()
	for _, want := range []string{
		`Mandatory attribute "mnt-by" is missing in object "aut-num"`,
		`100% sure about this`,
		"status 400",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "Warning only") {
		t.Errorf("error %q has a warning", msg)
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("400 must not map to ErrNotFound")
	}
}

func TestRetryOn503ThenSuccess(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), `"aut-num"`) {
			t.Errorf("body not resent on retry: %q", raw)
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	_, err := c.Update(t.Context(), "AS1", Object{Type: "aut-num", Attributes: []Attribute{{Name: "aut-num", Value: "AS1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}

func TestCreateDoesNotRetryAfterCutConnection(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}, withKey)
	_, err := c.Create(t.Context(), Object{Type: "aut-num", Attributes: []Attribute{{Name: "aut-num", Value: "AS1"}}})
	if err == nil || !strings.Contains(err.Error(), "may exist in RIPE") || !strings.Contains(err.Error(), "import") {
		t.Fatalf("err = %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestCreateDoesNotRetryOn5xx(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}, withKey)
	_, err := c.Create(t.Context(), Object{Type: "aut-num", Attributes: []Attribute{{Name: "aut-num", Value: "AS1"}}})
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok || apiErr.StatusCode != http.StatusBadGateway || !strings.Contains(err.Error(), "may exist in RIPE") {
		t.Fatalf("err = %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestCreateRetriesOn429(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	if _, err := c.Create(t.Context(), Object{Type: "aut-num", Attributes: []Attribute{{Name: "aut-num", Value: "AS1"}}}); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestRetryGivesUpAfterThreeTries(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}, nil)
	_, err := c.Get(t.Context(), "", "aut-num", "AS1")
	if apiErr, ok := errors.AsType[*APIError](err); !ok || apiErr.StatusCode != 429 {
		t.Fatalf("err = %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}

func TestNoRetryOn4xx(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}, nil)
	if _, err := c.Get(t.Context(), "", "aut-num", "AS1"); err == nil {
		t.Fatal("want error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestRetryStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.WriteHeader(http.StatusBadGateway)
	}, func(cfg *Config) { cfg.RetryWait = time.Hour })
	if _, err := c.Get(ctx, "", "aut-num", "AS1"); err == nil {
		t.Fatal("want error")
	}
}

func TestPasswordRedaction(t *testing.T) {
	const pw = "hunter2&x"
	const key = "QUJDOjEyMw=="
	check := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("want error")
		}
		for _, secret := range []string{pw, "hunter2%26x", key} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error %q leaks %q", err, secret)
			}
		}
	}
	mod := func(cfg *Config) { cfg.Passwords = []string{pw}; cfg.APIKey = key }

	t.Run("api error echoes secrets", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[{"severity":"Error","text":"bad %s and `+key+`","args":[{"value":"`+pw+`"}]}]}}`)
		}, mod)
		_, err := c.Get(t.Context(), "", "aut-num", "AS1")
		check(t, err)
		if !strings.Contains(err.Error(), redacted) {
			t.Errorf("error %q lacks the redaction marker", err)
		}
	})

	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		base := srv.URL
		srv.Close()
		c := New(Config{BaseURL: base, Source: "TEST", Passwords: []string{pw}, APIKey: key, RetryWait: time.Millisecond})
		_, err := c.Get(t.Context(), "", "aut-num", "AS1")
		check(t, err)
	})
}

func TestEmptyArguments(t *testing.T) {
	c := New(Config{})
	if _, err := c.Get(t.Context(), "", "", "x"); err == nil {
		t.Error("empty type: want error")
	}
	if _, err := c.Get(t.Context(), "", "aut-num", ""); err == nil {
		t.Error("empty key: want error")
	}
}

func TestDefaults(t *testing.T) {
	c := New(Config{})
	if c.baseURL != ProductionURL || c.source != "RIPE" || c.userAgent != "terraform-provider-ripe/dev" {
		t.Errorf("defaults = %q %q %q", c.baseURL, c.source, c.userAgent)
	}
}

func TestWriteWithoutCredentials(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the client must not send a request without credentials")
	}, nil)
	ctx := t.Context()
	if _, err := c.Create(ctx, Object{Type: "aut-num"}); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("Create error = %v", err)
	}
	if _, err := c.Update(ctx, "AS1", Object{Type: "aut-num"}); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("Update error = %v", err)
	}
	if _, err := c.Delete(ctx, "", "aut-num", "AS1", "r"); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("Delete error = %v", err)
	}
	for _, name := range []string{"api_key", "passwords"} {
		if !strings.Contains(ErrNoCredentials.Error(), name) {
			t.Errorf("error text does not name %s", name)
		}
	}
}

func TestSourceInURLAndBody(t *testing.T) {
	var gotPaths []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			var body wireRequest
			if err := json.UnmarshalRead(r.Body, &body); err != nil {
				t.Error(err)
			}
			if got := body.Objects.Object[0].Source.ID; got != "OTHER" {
				t.Errorf("body source = %q", got)
			}
		}
		_, _ = io.WriteString(w, okBody)
	}, withKey)
	ctx := t.Context()
	if _, err := c.Get(ctx, "OTHER", "aut-num", "AS1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create(ctx, Object{Type: "aut-num", Source: "OTHER"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Update(ctx, "AS1", Object{Type: "aut-num", Source: "OTHER"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, "OTHER", "aut-num", "AS1", "r"); err != nil {
		t.Fatal(err)
	}
	want := []string{"GET /OTHER/aut-num/AS1", "POST /OTHER/aut-num", "PUT /OTHER/aut-num/AS1", "DELETE /OTHER/aut-num/AS1"}
	if !slices.Equal(gotPaths, want) {
		t.Errorf("requests = %q, want %q", gotPaths, want)
	}
}

func TestWarningsOnSuccess(t *testing.T) {
	const body = `{"objects":{"object":[{"type":"mntner","source":{"id":"TEST"},"attributes":{"attribute":[{"name":"mntner","value":"X-MNT"}]}}]},
"errormessages":{"errormessage":[
{"severity":"Warning","text":"The API key %s expires on %s","args":[{"value":"abc"},{"value":"2027-01-01"}]},
{"severity":"Info","text":"Info only"},
{"severity":"Warning","text":"Leaked QUJD"}]}}`
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}, withKey)
	ctx := t.Context()
	for name, call := range map[string]func() (*Object, error){
		"get":    func() (*Object, error) { return c.Get(ctx, "", "mntner", "X-MNT") },
		"create": func() (*Object, error) { return c.Create(ctx, Object{Type: "mntner"}) },
		"update": func() (*Object, error) { return c.Update(ctx, "X-MNT", Object{Type: "mntner"}) },
	} {
		obj, err := call()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := []Message{
			{Severity: "Warning", Text: "The API key abc expires on 2027-01-01"},
			{Severity: "Warning", Text: "Leaked REDACTED"},
		}
		if !slices.Equal(obj.Warnings, want) {
			t.Errorf("%s: warnings = %v, want %v", name, obj.Warnings, want)
		}
	}
}

func TestDeleteWarnings(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[{"severity":"Warning","text":"Deleted %s","args":[{"value":"AS1"}]}]}}`)
	}, withKey)
	warnings, err := c.Delete(t.Context(), "", "aut-num", "AS1", "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0].Text != "Deleted AS1" {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestEncodePinsRequestBody(t *testing.T) {
	c := New(Config{BaseURL: "http://unused", Source: "TEST"})
	tests := []struct {
		name string
		obj  Object
		want string
	}{
		{
			name: "attributes with and without comment",
			obj: Object{Type: "aut-num", Attributes: []Attribute{
				{Name: "aut-num", Value: "AS64500"},
				{Name: "remarks", Value: "a <b> & \"c\" é", Comment: "note"},
			}},
			want: `{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[{"name":"aut-num","value":"AS64500"},{"name":"remarks","value":"a <b> & \"c\" é","comment":"note"}]}}]}}`,
		},
		{
			name: "no attributes gives an empty list, not null",
			obj:  Object{Type: "aut-num"},
			want: `{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[]}}]}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.encode("TEST", tt.obj)
			if err != nil {
				t.Fatal(err)
			}
			// Compare the meaning, not the escaping of <, > and &, which both JSON libraries treat as the same string.
			var a, b any
			if err := json.Unmarshal(got, &a); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.want), &b); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("body = %s, want %s", got, tt.want)
			}
			if strings.Contains(string(got), "null") {
				t.Errorf("body has null: %s", got)
			}
			if strings.Contains(string(got), `"comment":""`) || strings.Contains(string(got), `"type"`) || strings.Contains(string(got), "primary-key") {
				t.Errorf("body has a field that must be omitted: %s", got)
			}
		})
	}
}

func TestGetDecodesRealisticAnswer(t *testing.T) {
	const body = `{
  "link": {"type": "locator", "href": "https://rest.db.ripe.net/TEST/aut-num/AS64500"},
  "objects": {"object": [{
    "type": "aut-num",
    "link": {"type": "locator", "href": "https://rest.db.ripe.net/TEST/aut-num/AS64500"},
    "source": {"id": "TEST"},
    "primary-key": {"attribute": [{"name": "aut-num", "value": "AS64500"}]},
    "attributes": {"attribute": [
      {"name": "aut-num", "value": "AS64500"},
      {"name": "remarks", "value": "hello", "comment": "c1", "link": {"type": "locator", "href": "x"}},
      {"name": "mnt-by", "value": "FOO-MNT", "referenced-type": "mntner", "link": {"type": "locator", "href": "y"}},
      {"name": "source", "value": "TEST", "comment": "Filtered"}
    ]},
    "tags": {"tag": [{"id": "x"}]},
    "something-new": 42
  }]},
  "errormessages": {"errormessage": [
    {"severity": "Warning", "text": "Value %s differs for %s", "args": [{"value": "a"}, {"value": "b"}]},
    {"severity": "Info", "text": "info"}
  ]},
  "terms-and-conditions": {"type": "locator", "href": "https://docs.db.ripe.net/terms-conditions.html"}
}`
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}, nil)
	obj, err := c.Get(t.Context(), "", "aut-num", "AS64500")
	if err != nil {
		t.Fatal(err)
	}
	if obj.Type != "aut-num" || obj.Source != "TEST" {
		t.Errorf("type/source = %q/%q", obj.Type, obj.Source)
	}
	if len(obj.PrimaryKey) != 1 || obj.PrimaryKey[0] != (Attribute{Name: "aut-num", Value: "AS64500"}) {
		t.Errorf("primary key = %+v", obj.PrimaryKey)
	}
	want := []Attribute{
		{Name: "aut-num", Value: "AS64500"},
		{Name: "remarks", Value: "hello", Comment: "c1"},
		{Name: "mnt-by", Value: "FOO-MNT"},
		{Name: "source", Value: "TEST", Comment: "Filtered"},
	}
	if !slices.Equal(obj.Attributes, want) {
		t.Errorf("attributes = %+v", obj.Attributes)
	}
	if len(obj.Warnings) != 1 || obj.Warnings[0].Text != "Value a differs for b" {
		t.Errorf("warnings = %+v", obj.Warnings)
	}
}

func TestErrorAnswerDecodesMessages(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[{"severity":"Error","text":"Bad %s","args":[{"value":"thing"}]},{"severity":"Warning","text":"w"}]},"extra":{"x":1}}`)
	}, withKey)
	_, err := c.Create(t.Context(), Object{Type: "aut-num"})
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok {
		t.Fatalf("error = %v", err)
	}
	if len(apiErr.Messages) != 1 || apiErr.Messages[0].Text != "Bad thing" {
		t.Errorf("messages = %+v", apiErr.Messages)
	}
}

func TestErrorMessageNamesAttribute(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"errormessages":{"errormessage":[
{"severity":"Error","text":"Syntax error in %s","args":[{"value":"x y"}],"attribute":{"name":"remarks","value":"x y"}},
{"severity":"Error","text":"No attribute here"}]}}`)
	}, withKey)
	_, err := c.Create(t.Context(), Object{Type: "aut-num"})
	apiErr, ok := errors.AsType[*APIError](err)
	if !ok {
		t.Fatalf("error = %v", err)
	}
	if got := apiErr.Messages[0].Attribute; got != "remarks" {
		t.Errorf("attribute = %q, want remarks", got)
	}
	for _, want := range []string{"remarks: Syntax error in x y", "; No attribute here"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err.Error(), want)
		}
	}
	if strings.Contains(err.Error(), "remarks: No attribute") {
		t.Errorf("error %q names an attribute for a message without one", err.Error())
	}
}
