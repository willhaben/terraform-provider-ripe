package provider

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/willhaben/terraform-provider-ripe/internal/rpki"
)

const fakeRPKIKey = "good-key"

// fakeRPKIForbiddenPrefix is a prefix that the fake account does not hold.
const fakeRPKIForbiddenPrefix = "198.51.100.0/24"

type fakeROA struct {
	ASN           string `json:"asn"`
	Prefix        string `json:"prefix"`
	MaximalLength int    `json:"maximalLength"`
	Valids        int    `json:"_numberOfValidsCaused"`
	Invalids      int    `json:"_numberOfInvalidsCaused"`
}

// fakeRPKI is an in-memory RPKI Management API.
type fakeRPKI struct {
	t   *testing.T
	srv *httptest.Server
	mu  sync.Mutex
	roa []fakeROA

	inFlight, maxInFlight atomic.Int32
	publishCalls          atomic.Int32
}

func newFakeRPKI(t *testing.T) *fakeRPKI {
	t.Helper()
	f := &fakeRPKI{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /roas", f.handleList)
	mux.HandleFunc("POST /roas/publish", f.handlePublish)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// factories returns provider factories that use the fake server. The key is the one that the server accepts.
func (f *fakeRPKI) factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return f.factoriesWith(rpki.Config{APIKey: fakeRPKIKey})
}

// factoriesWith returns provider factories that use the fake server. Fields of cfg replace the provider settings.
func (f *fakeRPKI) factoriesWith(cfg rpki.Config) map[string]func() (tfprotov6.ProviderServer, error) {
	cfg.BaseURL = f.srv.URL
	cfg.RetryWait = time.Millisecond
	p := &ripeProvider{version: "test", rpkiConfig: &cfg}
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ripe": providerserver.NewProtocol6WithError(p),
	}
}

func (f *fakeRPKI) authorised(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("ncc-api-authorization") != fakeRPKIKey {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

func (f *fakeRPKI) handleList(w http.ResponseWriter, r *http.Request) {
	if !f.authorised(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]fakeROA{}, f.roa...)
	_ = json.MarshalWrite(w, out)
}

func (f *fakeRPKI) fail(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, map[string]string{"error": msg})
}

func (f *fakeRPKI) handlePublish(w http.ResponseWriter, r *http.Request) {
	if !f.authorised(w, r) {
		return
	}
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxInFlight.Load()
		if n <= m || f.maxInFlight.CompareAndSwap(m, n) {
			break
		}
	}
	f.publishCalls.Add(1)
	// A short delay lets parallel calls overlap when the client does not serialise them.
	time.Sleep(15 * time.Millisecond)

	type entry struct {
		ASN           string `json:"asn"`
		Prefix        string `json:"prefix"`
		MaximalLength string `json:"maximalLength"`
	}
	var body struct {
		Added   []entry `json:"added"`
		Deleted []entry `json:"deleted"`
	}
	raw, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(raw, &body); err != nil {
		f.fail(w, http.StatusBadRequest, "Invalid Json")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	next := append([]fakeROA{}, f.roa...)
	for _, d := range body.Deleted {
		length, _ := strconv.Atoi(d.MaximalLength)
		idx := -1
		for i, x := range next {
			if x.ASN == d.ASN && x.Prefix == d.Prefix && x.MaximalLength == length {
				idx = i
			}
		}
		if idx < 0 {
			f.fail(w, http.StatusBadRequest, "ROA not found")
			return
		}
		next = append(next[:idx], next[idx+1:]...)
	}
	for _, a := range body.Added {
		length, err := strconv.Atoi(a.MaximalLength)
		if err != nil {
			f.fail(w, http.StatusBadRequest, "Invalid Json")
			return
		}
		if a.Prefix == fakeRPKIForbiddenPrefix {
			f.fail(w, http.StatusForbidden, "You are not a holder of the prefix "+a.Prefix)
			return
		}
		for _, x := range next {
			if x.ASN == a.ASN && x.Prefix == a.Prefix && x.MaximalLength == length {
				f.fail(w, http.StatusBadRequest, "ROA exists")
				return
			}
		}
		next = append(next, fakeROA{ASN: a.ASN, Prefix: a.Prefix, MaximalLength: length, Valids: 2, Invalids: 1})
	}
	f.roa = next
}

func (f *fakeRPKI) has(asn, prefix string, maxLength int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.roa {
		if x.ASN == asn && x.Prefix == prefix && x.MaximalLength == maxLength {
			return true
		}
	}
	return false
}

func (f *fakeRPKI) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.roa)
}

// seed adds a ROA without a publish call.
func (f *fakeRPKI) seed(asn, prefix string, maxLength int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roa = append(f.roa, fakeROA{ASN: asn, Prefix: prefix, MaximalLength: maxLength})
}

// drop removes a ROA without a publish call, to simulate a change outside Terraform.
func (f *fakeRPKI) drop(asn, prefix string, maxLength int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, x := range f.roa {
		if x.ASN == asn && x.Prefix == prefix && x.MaximalLength == maxLength {
			f.roa = append(f.roa[:i], f.roa[i+1:]...)
			return
		}
	}
}
