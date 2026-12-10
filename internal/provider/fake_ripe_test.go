package provider

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
	"golang.org/x/text/unicode/norm"
)

const (
	fakeSource = "TEST"
	// fakeOtherSource is a second source, to test a resource whose source differs from the provider source.
	fakeOtherSource = "TEST-NONAUTH"
)

// fakeSources are the sources that the fake server serves.
var fakeSources = []string{fakeSource, fakeOtherSource}

// fakeAutoKey matches AUTO- followed by digits and optional letters, in any case.
var fakeAutoKey = regexp.MustCompile(`(?i)^AUTO-[0-9]+[a-z]*$`)

type fakeAttr struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type fakeAttrs struct {
	Attribute []fakeAttr `json:"attribute"`
}

type fakeObject struct {
	Type   string `json:"type,omitempty"`
	Source struct {
		ID string `json:"id"`
	} `json:"source"`
	PrimaryKey *fakeAttrs `json:"primary-key,omitempty"`
	Attributes fakeAttrs  `json:"attributes"`
}

type fakeBody struct {
	Objects struct {
		Object []fakeObject `json:"object"`
	} `json:"objects"`
	ErrorMessages *struct {
		ErrorMessage []fakeMessage `json:"errormessage"`
	} `json:"errormessages,omitempty"`
}

type fakeError struct {
	ErrorMessages struct {
		ErrorMessage []fakeMessage `json:"errormessage"`
	} `json:"errormessages"`
}

type fakeMessage struct {
	Severity  string `json:"severity"`
	Text      string `json:"text"`
	Attribute *struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"attribute,omitempty"`
	Args []struct {
		Value string `json:"value"`
	} `json:"args"`
}

// fakeRIPE is an in-memory RIPE Database. It normalises values and filters auth lines like the real API.
type fakeRIPE struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	objects map[string][]ripe.Attribute
	seq     int
	// usedKeys holds each nic-hdl and organisation ID that was ever created, because RIPE never frees them. A person and a role share one namespace.
	usedKeys map[string]bool
	specs    map[string]ObjectSpec
	// echoPassword makes the 401 error text hold the rejected password, to test redaction.
	echoPassword bool
	// unmatchedKey makes the fake filter mntner and irt objects on read, as RIPE does for an API key that does not match.
	unmatchedKey bool
	// strictRefs makes the fake check references like RIPE: a reference must name an existing object, and an object that others reference cannot be deleted.
	strictRefs bool
	// lag is the number of GET requests that answer 404 for a new object, as RIPE does for up to 10 seconds after a write.
	lag int
	// hidden counts the GET requests that still answer 404 for each stored key.
	hidden map[string]int
	// warning is a Warning message that the fake adds to each successful answer.
	warning string
}

func newFakeRIPE(t *testing.T) *fakeRIPE {
	t.Helper()
	f := &fakeRIPE{t: t, objects: map[string][]ripe.Attribute{}, hidden: map[string]int{}, usedKeys: map[string]bool{}, specs: map[string]ObjectSpec{}}
	for _, s := range generatedSpecs {
		f.specs[s.RipeType] = s
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{source}/{type}/{key}", f.handleGet)
	mux.HandleFunc("POST /{source}/{type}", f.handleCreate)
	mux.HandleFunc("PUT /{source}/{type}/{key}", f.handleUpdate)
	mux.HandleFunc("DELETE /{source}/{type}/{key}", f.handleDelete)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// factories returns provider factories that use the fake server with the source and the password that it accepts.
func (f *fakeRIPE) factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return f.factoriesWith(ripe.Config{Source: fakeSource, Passwords: []string{"secret"}})
}

// factoriesWith returns provider factories that use the fake server. Fields of cfg replace the provider settings.
func (f *fakeRIPE) factoriesWith(cfg ripe.Config) map[string]func() (tfprotov6.ProviderServer, error) {
	cfg.BaseURL = f.srv.URL
	cfg.RetryWait = time.Millisecond
	p := &ripeProvider{version: "test", ripeConfig: &cfg}
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ripe": providerserver.NewProtocol6WithError(p),
	}
}

func storeKey(source, objType, key string) string {
	return source + " " + objType + " " + strings.ToUpper(key)
}

// stored returns a copy of the unfiltered attributes in the default source, or nil.
func (f *fakeRIPE) stored(objType, key string) []ripe.Attribute {
	return f.storedIn(fakeSource, objType, key)
}

func (f *fakeRIPE) storedIn(source, objType, key string) []ripe.Attribute {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.objects[storeKey(source, objType, key)])
}

// values returns the stored values of one attribute name.
func (f *fakeRIPE) values(objType, key, name string) []string {
	var out []string
	for _, a := range f.stored(objType, key) {
		if a.Name == name {
			out = append(out, a.Value)
		}
	}
	return out
}

// setValue changes one stored single-valued attribute, as a change outside Terraform does.
func (f *fakeRIPE) setValue(objType, key, name, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	attrs := f.objects[storeKey(fakeSource, objType, key)]
	for i := range attrs {
		if attrs[i].Name == name {
			attrs[i].Value = value
		}
	}
}

// addValue appends one attribute before created, as RIPE NCC does when it sets sponsoring-org outside Terraform.
func (f *fakeRIPE) addValue(objType, key, name, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := storeKey(fakeSource, objType, key)
	attrs := f.objects[k]
	i := slices.IndexFunc(attrs, func(a ripe.Attribute) bool { return a.Name == createdAttr })
	if i < 0 {
		i = len(attrs)
	}
	f.objects[k] = slices.Insert(attrs, i, ripe.Attribute{Name: name, Value: value})
}

func (f *fakeRIPE) remove(objType, key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, storeKey(fakeSource, objType, key))
}

func (f *fakeRIPE) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.objects)
}

func writeFakeError(w http.ResponseWriter, status int, text string, args ...string) {
	var body fakeError
	m := fakeMessage{Severity: "Error", Text: text}
	for _, a := range args {
		m.Args = append(m.Args, struct {
			Value string `json:"value"`
		}{a})
	}
	body.ErrorMessages.ErrorMessage = []fakeMessage{m, {Severity: "Warning", Text: "This is a warning"}}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, body)
}

// writeFakeAttrError writes an error message that names the attribute and its value.
func writeFakeAttrError(w http.ResponseWriter, status int, attrName, attrValue, text string, args ...string) {
	var body fakeError
	m := fakeMessage{Severity: "Error", Text: text}
	m.Attribute = &struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}{attrName, attrValue}
	for _, a := range args {
		m.Args = append(m.Args, struct {
			Value string `json:"value"`
		}{a})
	}
	body.ErrorMessages.ErrorMessage = []fakeMessage{m}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, body)
}

// fakeRefTargets lists the object types that an attribute can reference. It is a subset of the RIPE rules.
var fakeRefTargets = map[string][]string{
	"mnt-by":      {"mntner"},
	"mnt-lower":   {"mntner"},
	"mnt-routes":  {"mntner"},
	"mnt-domains": {"mntner"},
	"mnt-ref":     {"mntner"},
	"admin-c":     {"person", "role"},
	"tech-c":      {"person", "role"},
	"zone-c":      {"person", "role"},
	"abuse-c":     {"role", "person"},
	"org":         {"organisation"},
}

// refKey returns the object key that a reference value names. A mnt-routes value can have a list of prefixes after the key.
func refKey(value string) string {
	key, _, _ := strings.Cut(strings.TrimSpace(value), " ")
	return key
}

// missingRef returns the first reference that names no object. The object itself counts as existing. The caller holds the lock.
func (f *fakeRIPE) missingRef(source string, spec ObjectSpec, attrs []ripe.Attribute) (name, value string) {
	own := f.keyOf(spec, attrs)
	for _, a := range attrs {
		targets, ok := fakeRefTargets[a.Name]
		if !ok || a.Value == "" {
			continue
		}
		key := refKey(a.Value)
		if slices.Contains(targets, spec.RipeType) && strings.EqualFold(key, own) {
			continue
		}
		if !slices.ContainsFunc(targets, func(t string) bool { _, found := f.objects[storeKey(source, t, key)]; return found }) {
			return a.Name, key
		}
	}
	return "", ""
}

// isReferenced reports whether another object references the object. An aut-num is exempt. The caller holds the lock.
func (f *fakeRIPE) isReferenced(source, objType, key string) bool {
	if objType == "aut-num" {
		return false
	}
	self := storeKey(source, objType, key)
	for k, attrs := range f.objects {
		if k == self || !strings.HasPrefix(k, source+" ") {
			continue
		}
		for _, a := range attrs {
			if targets, ok := fakeRefTargets[a.Name]; ok && slices.Contains(targets, objType) && strings.EqualFold(refKey(a.Value), key) {
				return true
			}
		}
	}
	return false
}

func (f *fakeRIPE) checkRequest(w http.ResponseWriter, r *http.Request, write bool) (ObjectSpec, bool) {
	if !slices.Contains(fakeSources, r.PathValue("source")) {
		writeFakeError(w, http.StatusBadRequest, "Invalid source %s", r.PathValue("source"))
		return ObjectSpec{}, false
	}
	spec, ok := f.specs[r.PathValue("type")]
	if !ok {
		writeFakeError(w, http.StatusBadRequest, "Invalid object type: %s", r.PathValue("type"))
		return ObjectSpec{}, false
	}
	if pw := r.URL.Query().Get("password"); write && pw != "secret" {
		if f.echoPassword {
			writeFakeError(w, http.StatusUnauthorized, "Authorisation failed for password %s", pw)
			return ObjectSpec{}, false
		}
		writeFakeError(w, http.StatusUnauthorized, "Authorisation failed")
		return ObjectSpec{}, false
	}
	return spec, true
}

// filtersSource reports whether RIPE filters the object on read: the request has no credential, or its key does not match.
func (f *fakeRIPE) filtersSource(r *http.Request, spec ObjectSpec) bool {
	if spec.RipeType != "mntner" && spec.RipeType != "irt" {
		return false
	}
	authed := r.Header.Get("Authorization") != "" || r.URL.Query().Get("password") == "secret"
	return f.unmatchedKey || !authed
}

func (f *fakeRIPE) writeObject(w http.ResponseWriter, source string, spec ObjectSpec, attrs []ripe.Attribute, filterSource bool) {
	obj := fakeObject{Type: spec.RipeType, PrimaryKey: &fakeAttrs{}}
	obj.Source.ID = source
	for _, a := range attrs {
		if a.Name == "auth" && a.Value != "" {
			// The API hides auth values. It keeps the first word, for example MD5-PW or SSO.
			a = ripe.Attribute{Name: a.Name, Value: strings.Fields(a.Value)[0], Comment: "Filtered"}
		}
		if a.Name == sourceAttr && filterSource {
			a.Comment = "Filtered"
		}
		obj.Attributes.Attribute = append(obj.Attributes.Attribute, fakeAttr(a))
	}
	for _, k := range spec.primaryKeyAttrs() {
		for _, a := range attrs {
			if a.Name == k.RipeName {
				obj.PrimaryKey.Attribute = append(obj.PrimaryKey.Attribute, fakeAttr{Name: a.Name, Value: a.Value})
				break
			}
		}
	}
	var body fakeBody
	body.Objects.Object = []fakeObject{obj}
	if f.warning != "" {
		body.ErrorMessages = &struct {
			ErrorMessage []fakeMessage `json:"errormessage"`
		}{[]fakeMessage{{Severity: "Warning", Text: f.warning}, {Severity: "Info", Text: "Info only"}}}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, body)
}

func (f *fakeRIPE) handleGet(w http.ResponseWriter, r *http.Request) {
	spec, ok := f.checkRequest(w, r, false)
	if !ok {
		return
	}
	attrs := f.storedIn(r.PathValue("source"), spec.RipeType, r.PathValue("key"))
	if attrs != nil && f.consumeLag(storeKey(r.PathValue("source"), spec.RipeType, r.PathValue("key"))) {
		attrs = nil
	}
	if attrs == nil {
		writeFakeError(w, http.StatusNotFound, "ERROR:101: no entries found")
		return
	}
	f.writeObject(w, r.PathValue("source"), spec, attrs, f.filtersSource(r, spec))
}

// consumeLag reports whether this GET request still sees no object, and counts it.
func (f *fakeRIPE) consumeLag(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hidden[key] > 0 {
		f.hidden[key]--
		return true
	}
	return false
}

// readBody decodes and normalises the request object. It writes an error and returns nil on failure.
func (f *fakeRIPE) readBody(w http.ResponseWriter, r *http.Request, spec ObjectSpec) []ripe.Attribute {
	var body fakeBody
	if err := json.UnmarshalRead(r.Body, &body); err != nil || len(body.Objects.Object) != 1 {
		writeFakeError(w, http.StatusBadRequest, "Invalid request body")
		return nil
	}
	obj := body.Objects.Object[0]
	if obj.Source.ID != r.PathValue("source") {
		writeFakeError(w, http.StatusBadRequest, "The source %s in the body does not match the source %s in the URL", obj.Source.ID, r.PathValue("source"))
		return nil
	}
	var attrs []ripe.Attribute
	for _, a := range obj.Attributes.Attribute {
		if a.Name == createdAttr || a.Name == lastModifiedAttr {
			continue
		}
		value, comment, _ := strings.Cut(a.Value, "#")
		value = strings.Join(strings.Fields(value), " ")
		comment = cmp.Or(strings.TrimSpace(comment), a.Comment)
		if a.Name == "aut-num" || a.Name == "origin" {
			value = strings.ToUpper(value)
		}
		value = rewriteValue(a.Name, strings.ReplaceAll(norm.NFC.String(value), "\u00ad", "-"))
		if len(attrs) == 0 || a.Name == sourceAttr {
			// RIPE removes an end-of-line comment from the first attribute and from source.
			comment = ""
		}
		attrs = append(attrs, ripe.Attribute{Name: a.Name, Value: value, Comment: comment})
	}
	for _, a := range spec.Attrs {
		if a.Required && !slices.ContainsFunc(attrs, func(x ripe.Attribute) bool { return x.Name == a.RipeName }) {
			writeFakeError(w, http.StatusBadRequest, "Mandatory attribute \"%s\" is missing", a.RipeName)
			return nil
		}
	}
	return attrs
}

// finish adds the server-made values: AUTO keys, status and timestamps before source.
func (f *fakeRIPE) finish(spec ObjectSpec, attrs []ripe.Attribute, created string) []ripe.Attribute {
	f.seq++
	stamp := fmt.Sprintf("2026-12-09T10:%02d:00Z", f.seq)
	if created == "" {
		created = stamp
	}
	for i, a := range attrs {
		if fakeAutoKey.MatchString(a.Value) && (a.Name == "nic-hdl" || a.Name == "organisation" || a.Name == "key-cert") {
			if a.Name == "key-cert" {
				attrs[i].Value = fmt.Sprintf("X509-%d", f.seq)
				continue
			}
			attrs[i].Value = fmt.Sprintf("FK%d-TEST", f.seq)
			if a.Name == "organisation" {
				attrs[i].Value = "ORG-" + attrs[i].Value
			}
		}
	}
	if spec.RipeType == "aut-num" && !slices.ContainsFunc(attrs, func(x ripe.Attribute) bool { return x.Name == "status" }) {
		attrs = append(attrs, ripe.Attribute{Name: "status", Value: "OTHER"})
	}
	i := slices.IndexFunc(attrs, func(x ripe.Attribute) bool { return x.Name == sourceAttr })
	return slices.Insert(attrs, i, ripe.Attribute{Name: createdAttr, Value: created}, ripe.Attribute{Name: lastModifiedAttr, Value: stamp})
}

func (f *fakeRIPE) keyOf(spec ObjectSpec, attrs []ripe.Attribute) string {
	var b strings.Builder
	for _, k := range spec.primaryKeyAttrs() {
		for _, a := range attrs {
			if a.Name == k.RipeName {
				b.WriteString(a.Value)
				break
			}
		}
	}
	return b.String()
}

func (f *fakeRIPE) handleCreate(w http.ResponseWriter, r *http.Request) {
	spec, ok := f.checkRequest(w, r, true)
	if !ok {
		return
	}
	attrs := f.readBody(w, r, spec)
	if attrs == nil {
		return
	}
	f.mu.Lock()
	attrs = f.finish(spec, attrs, "")
	if f.strictRefs {
		if name, value := f.missingRef(r.PathValue("source"), spec, attrs); name != "" {
			f.mu.Unlock()
			writeFakeAttrError(w, http.StatusBadRequest, name, value, "Unknown object referenced %s", value)
			return
		}
	}
	k := storeKey(r.PathValue("source"), spec.RipeType, f.keyOf(spec, attrs))
	_, exists := f.objects[k]
	reuseKey := fakeReuseKey(r.PathValue("source"), spec.RipeType, f.keyOf(spec, attrs))
	reused := reuseKey != "" && !exists && (f.usedKeys[reuseKey] || f.sharedKeyExists(r.PathValue("source"), spec.RipeType, f.keyOf(spec, attrs)))
	if !exists && !reused {
		f.objects[k] = attrs
		f.hidden[k] = f.lag
		if reuseKey != "" {
			f.usedKeys[reuseKey] = true
		}
	}
	f.mu.Unlock()
	if reused {
		writeFakeError(w, http.StatusBadRequest, "%s already exists or was deleted, and RIPE does not allow its reuse", f.keyOf(spec, attrs))
		return
	}
	if exists {
		writeFakeError(w, http.StatusConflict, "Enforced new keyword specified, but the object already exists in the database")
		return
	}
	f.writeObject(w, r.PathValue("source"), spec, attrs, false)
}

// fakeReuseKey names the namespace of a key that RIPE never frees, or returns an empty string. A person and a role share the nic-hdl namespace.
func fakeReuseKey(source, objType, key string) string {
	switch objType {
	case "person", "role":
		return source + " nic-hdl " + strings.ToUpper(key)
	case "organisation":
		return source + " organisation " + strings.ToUpper(key)
	}
	return ""
}

// sharedKeyExists reports a stored person or role with the nic-hdl, also when the test stored it without a create call. The caller holds the lock.
func (f *fakeRIPE) sharedKeyExists(source, objType, key string) bool {
	if objType != "person" && objType != "role" {
		return false
	}
	for _, t := range []string{"person", "role"} {
		if _, ok := f.objects[storeKey(source, t, key)]; ok {
			return true
		}
	}
	return false
}

func (f *fakeRIPE) handleUpdate(w http.ResponseWriter, r *http.Request) {
	spec, ok := f.checkRequest(w, r, true)
	if !ok {
		return
	}
	attrs := f.readBody(w, r, spec)
	if attrs == nil {
		return
	}
	key := r.PathValue("key")
	f.mu.Lock()
	old, exists := f.objects[storeKey(r.PathValue("source"), spec.RipeType, key)]
	if exists {
		created := ""
		for _, a := range old {
			if a.Name == createdAttr {
				created = a.Value
			}
		}
		// RIPE rejects the removal of sponsoring-org by a maintainer that is not RIPE NCC.
		if slices.ContainsFunc(old, func(a ripe.Attribute) bool { return a.Name == "sponsoring-org" }) &&
			!slices.ContainsFunc(attrs, func(a ripe.Attribute) bool { return a.Name == "sponsoring-org" }) {
			f.mu.Unlock()
			writeFakeError(w, http.StatusForbidden, "Only the RIPE NCC can remove the sponsoring-org attribute")
			return
		}
		attrs = f.finish(spec, attrs, created)
		if !strings.EqualFold(f.keyOf(spec, attrs), key) {
			f.mu.Unlock()
			writeFakeError(w, http.StatusBadRequest, "Primary key %s does not match the object", key)
			return
		}
		if f.strictRefs {
			if name, value := f.missingRef(r.PathValue("source"), spec, attrs); name != "" {
				f.mu.Unlock()
				writeFakeAttrError(w, http.StatusBadRequest, name, value, "Unknown object referenced %s", value)
				return
			}
		}
		if sameExceptStamp(old, attrs) {
			// RIPE does not change an object, and so not last-modified, for a PUT with no change.
			attrs = old
		}
		f.objects[storeKey(r.PathValue("source"), spec.RipeType, key)] = attrs
	}
	f.mu.Unlock()
	if !exists {
		writeFakeError(w, http.StatusNotFound, "ERROR:101: no entries found")
		return
	}
	f.writeObject(w, r.PathValue("source"), spec, attrs, false)
}

func (f *fakeRIPE) handleDelete(w http.ResponseWriter, r *http.Request) {
	spec, ok := f.checkRequest(w, r, true)
	if !ok {
		return
	}
	if r.URL.Query().Get("reason") == "" {
		writeFakeError(w, http.StatusBadRequest, "Reason is missing")
		return
	}
	k := storeKey(r.PathValue("source"), spec.RipeType, r.PathValue("key"))
	f.mu.Lock()
	attrs, exists := f.objects[k]
	if exists && f.strictRefs {
		if f.isReferenced(r.PathValue("source"), spec.RipeType, r.PathValue("key")) {
			f.mu.Unlock()
			writeFakeError(w, http.StatusBadRequest, "Object [%s] %s is referenced from other objects", spec.RipeType, r.PathValue("key"))
			return
		}
	}
	delete(f.objects, k)
	f.mu.Unlock()
	if !exists {
		writeFakeError(w, http.StatusNotFound, "ERROR:101: no entries found")
		return
	}
	f.writeObject(w, r.PathValue("source"), spec, attrs, false)
}

// sameExceptStamp reports whether two stored objects differ only in last-modified.
func sameExceptStamp(a, b []ripe.Attribute) bool {
	strip := func(in []ripe.Attribute) []ripe.Attribute {
		return slices.DeleteFunc(slices.Clone(in), func(x ripe.Attribute) bool { return x.Name == lastModifiedAttr })
	}
	return slices.Equal(strip(a), strip(b))
}

// fakeASZeros matches an AS number with leading zeros: AS (group 1), the zeros (group 2) and the number (group 3).
var fakeASZeros = regexp.MustCompile(`^(AS)(0+)([0-9]+)$`)

// rewriteValue changes a key value as RIPE does: an inetnum prefix becomes a range, an inet6num gets canonical form,
// a reverse domain and an nserver host lose the trailing dot, and an AS number loses its leading zeros.
func rewriteValue(name, value string) string {
	switch name {
	case "inetnum":
		p, err := netip.ParsePrefix(value)
		if err != nil || !p.Addr().Is4() {
			return value
		}
		p = p.Masked()
		last := p.Addr().As4()
		for i := range 32 - p.Bits() {
			last[3-i/8] |= 1 << (i % 8)
		}
		return p.Addr().String() + " - " + netip.AddrFrom4(last).String()
	case "inet6num":
		if p, err := netip.ParsePrefix(value); err == nil {
			return p.Masked().String()
		}
	case "domain":
		return strings.TrimSuffix(value, ".")
	case "nserver":
		host, rest, found := strings.Cut(value, " ")
		if found {
			return strings.TrimSuffix(host, ".") + " " + rest
		}
		return strings.TrimSuffix(host, ".")
	case "aut-num", "origin":
		return fakeASZeros.ReplaceAllString(value, "${1}${3}")
	}
	return value
}

// fakeRequest sends one write request to the fake and returns the status.
func fakeRequest(t *testing.T, f *fakeRIPE, method, path string, attrs ...fakeAttr) int {
	t.Helper()
	var obj fakeObject
	obj.Source.ID = fakeSource
	obj.Attributes.Attribute = attrs
	var body fakeBody
	body.Objects.Object = []fakeObject{obj}
	var buf bytes.Buffer
	if err := json.MarshalWrite(&buf, body); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, f.srv.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

func personAttrs(hdl string) []fakeAttr {
	return []fakeAttr{
		{Name: "person", Value: "John Doe"}, {Name: "address", Value: "Street 1"}, {Name: "phone", Value: "+43 1 234 5678"}, {Name: "e-mail", Value: "john@example.net"},
		{Name: "nic-hdl", Value: hdl}, {Name: "mnt-by", Value: "TEST-MNT"}, {Name: "source", Value: fakeSource},
	}
}

func TestFakeRejectsReusedNicHdl(t *testing.T) {
	f := newFakeRIPE(t)
	const create = "/" + fakeSource + "/person?password=secret"
	if got := fakeRequest(t, f, http.MethodPost, create, personAttrs("TST1-TEST")...); got != http.StatusOK {
		t.Fatalf("first create status = %d", got)
	}
	del := "/" + fakeSource + "/person/TST1-TEST?password=secret&reason=test"
	if got := fakeRequest(t, f, http.MethodDelete, del); got != http.StatusOK {
		t.Fatalf("delete status = %d", got)
	}
	if got := fakeRequest(t, f, http.MethodPost, create, personAttrs("TST1-TEST")...); got != http.StatusBadRequest {
		t.Errorf("create with a deleted nic-hdl status = %d, want 400", got)
	}
	// An AUTO key still gets a fresh value.
	if got := fakeRequest(t, f, http.MethodPost, create, personAttrs("AUTO-1")...); got != http.StatusOK {
		t.Errorf("create with AUTO-1 status = %d, want 200", got)
	}
}

func TestFakeRejectsReusedOrganisationID(t *testing.T) {
	f := newFakeRIPE(t)
	const create = "/" + fakeSource + "/organisation?password=secret"
	attrs := func(id string) []fakeAttr {
		var out []fakeAttr
		for _, a := range f.specs["organisation"].Attrs {
			if a.Required && a.RipeName != "organisation" && a.RipeName != sourceAttr {
				out = append(out, fakeAttr{Name: a.RipeName, Value: "TEST-MNT"})
			}
		}
		return append(out, fakeAttr{Name: "organisation", Value: id}, fakeAttr{Name: sourceAttr, Value: fakeSource})
	}
	if got := fakeRequest(t, f, http.MethodPost, create, attrs("ORG-TST1-TEST")...); got != http.StatusOK {
		t.Fatalf("first create status = %d", got)
	}
	del := "/" + fakeSource + "/organisation/ORG-TST1-TEST?password=secret&reason=test"
	if got := fakeRequest(t, f, http.MethodDelete, del); got != http.StatusOK {
		t.Fatalf("delete status = %d", got)
	}
	if got := fakeRequest(t, f, http.MethodPost, create, attrs("ORG-TST1-TEST")...); got != http.StatusBadRequest {
		t.Errorf("create with a deleted organisation ID status = %d, want 400", got)
	}
}
