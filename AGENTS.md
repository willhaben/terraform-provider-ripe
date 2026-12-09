# terraform-provider-ripe

A Terraform provider that manages objects in the RIPE Database through the RIPE RESTful API. It uses the Terraform Plugin Framework (`github.com/hashicorp/terraform-plugin-framework`), not SDKv2.

This file is the plan and the rules for agents. Each task in "Tasks" is a unit that one agent can do alone. Do the tasks in dependency order. When a task is done, set its status to `done` and write down any decision that later tasks need.

## Rules for agents

- Read this whole file before you start a task. Do only the task you got. If the task needs a change to a decision in this file, stop and report it; do not change the design yourself.
- Comments: single-line only, no block or banner comments. Explain why, not what. Always describe what a regex matches.
- Docs and descriptions: ASD-STE100 Simplified Technical English, short sentences, prose over bullets.
- Do not hand-write per-object Go code that the generator (task T2) can produce.
- Every task ends with `go build ./... && go vet ./... && go test ./...` green. Do not run acceptance tests (`TF_ACC=1`) unless the task says so.
- Never call the production RIPE Database (`rest.db.ripe.net`) from tests or scripts with write methods. Use the TEST database for writes. Read-only GETs to production metadata endpoints are allowed.
- Use the latest released versions of the HashiCorp libraries (`go get ...@latest`).

## Decisions

### Module and layout

This is a Terraform provider, published in the public Terraform Registry. Repository: https://github.com/willhaben/terraform-provider-ripe. Go module path: `github.com/willhaben/terraform-provider-ripe`. Registry address: `registry.terraform.io/willhaben/ripe`.

The provider name is `ripe`, not `ripe-db`, so resource types are `ripe_<type>` without a provider alias, and other RIPE NCC APIs (for example RPKI ROAs) can be added later as `ripe_*` resources. The RIPE client stays in this repository under `internal/ripe` because the provider is its only user. Keep it free of Terraform imports so that it can move to its own package later.

```
main.go                          provider server entry point
internal/ripe/                   HTTP client for the RIPE REST API, no Terraform imports
internal/provider/provider.go    provider schema, configure, resource list
internal/provider/object_resource.go   one generic resource implementation for all object types
internal/provider/mapping.go     RIPE attribute list <-> Terraform values, normalisation
internal/provider/objecttypes_gen.go   generated object type specs (T2), do not edit
internal/provider/overrides.go   hand-written spec overrides per object type
internal/gen/                    generator program (go:generate)
internal/gen/templates/*.json    committed RIPE metadata templates, input of the generator
examples/, docs/                 tfplugindocs input and output
```

### One generic resource, driven by specs

RIPE objects are all the same shape: an ordered list of `name: value` attributes. So there is one generic resource type, `objectResource`, configured by an `ObjectSpec`:

```go
type AttrSpec struct {
    RipeName  string // "mnt-by"
    TfName    string // "mnt_by"
    Required  bool   // MANDATORY in the template
    Multiple  bool   // cardinality MULTIPLE -> list(string), else string
    PrimaryKey bool  // part of the primary key -> RequiresReplace
    Computed  bool   // server-set or server-generated (see below)
    Sensitive bool
}
type ObjectSpec struct {
    RipeType string // "aut-num"
    TfType   string // "ripe_aut_num"
    Attrs    []AttrSpec // in template order; this order is used when the object is written
}
```

The Terraform type name is `ripe_` plus the RIPE type with `-` replaced by `_`. Attribute names also replace `-` with `_`.

### Object types in scope

Generated resources: `aut-num`, `as-set`, `route`, `route6`, `route-set`, `filter-set`, `peering-set`, `rtr-set`, `inet-rtr`, `inetnum`, `inet6num`, `domain`, `person`, `role`, `mntner`, `organisation`, `irt`, `key-cert`.

Out of scope: `as-block` (RIPE NCC only), `poem`, `poetic-form`.

Hand-written resource: `ripe_roa` (see "RPKI ROAs"). It is not a database object.

### Field coverage

Every attribute in the RIPE metadata template of an object type must be in the Terraform schema of its resource. There is no way to skip an attribute. Attributes that the user cannot set (`created`, `last-modified`, and GENERATED attributes) are Computed, not left out. `source` is the provider-level attribute described in "Schema rules", but it is still in the schema.

This is enforced by a test, not by review: `TestSpecCoverage` in `internal/provider` loads every file in `internal/gen/templates/` and fails if any template attribute has no matching schema attribute, or if the schema has an attribute (other than `id`) that is not in the template. The test also checks that Required, list or string, and Computed match the template rules. When RIPE adds an attribute, a template refresh (`make templates`) plus `go generate` must be enough to cover it, and the test catches a stale spec.

For `ripe_roa`, the same rule applies against the RPKI API request and response schema: every field of a ROA in the API is in the schema, and `TestRoaCoverage` checks the field list written down in "RPKI ROAs".

### Schema rules

Every resource gets these extra attributes besides the generated ones:

- `id` (computed): the primary key string as the API returns it in `primary-key`, for example `AS64500` or `192.0.2.0/24AS64500` for a route. Use it for import.
- `source` (optional, computed): defaults to the provider `source`. RequiresReplace.
- `created`, `last_modified` (computed, read-only): from the server. Use `UseStateForUnknown` on `created`.

Attribute mapping from the template: MANDATORY -> Required, OPTIONAL/GENERATED -> Optional. GENERATED attributes other than `created`, `last-modified` and `source` are Optional+Computed. Cardinality SINGLE -> `types.String`, MULTIPLE -> `types.List` of strings (a list, not a set, because RIPE keeps the order and order matters for `remarks`, `import`, `export` and so on).

Overrides in `overrides.go` (hand-written, small):

- `person.nic-hdl`, `role.nic-hdl`, `organisation.organisation`: Optional+Computed, so the user can send `AUTO-1` or leave it empty and get the server value. If empty on create, send `AUTO-1`.
- `mntner.auth`, `irt.auth`: Sensitive, with write-only companions. See "Write-only attributes".
- `key-cert`: `method`, `owner`, `fingerpr` are GENERATED; Computed only.
- `organisation.org-type` for users: the template says MANDATORY; keep it.
- `inetnum`/`inet6num` key is a range or prefix; keep it as a string, RequiresReplace.

### Values and drift

The API can change how a value looks (case, spacing, `AS64500` vs `as64500`, an end-of-line comment split into `comment`). To avoid "Provider produced inconsistent result" and false diffs:

- On create and update, write the planned values to state. Only take computed attributes from the response.
- On read, for each attribute, rebuild the value as `value` + ` # ` + `comment` when the API gives a comment. Compare it with the prior state value after normalisation (trim, collapse inner whitespace, lowercase). If they are equal, keep the state value. Else store the API value, so real drift shows up.
- Multi-valued attributes compare item by item in order with the same rule.

### RPKI ROAs (`ripe_roa`)

A ROA (Route Origin Authorisation) is a signed RPKI statement that an AS may announce a prefix up to a maximum length. It is not in the RIPE Database. It is managed through the RIPE NCC RPKI Management API: https://www.ripe.net/publications/documentation/developer-documentation/rpki-management-api/. That API uses its own API key, made in the LIR Portal, sent in the `ncc-api-authorization` header. The `?key=` query parameter is deprecated; do not use it.

Known from the docs, to be confirmed in T9 before coding: `GET {base}/roas` lists all ROAs of the account; `POST {base}/roas/publish` takes `{"added": [...], "deleted": [...]}` and applies both lists in one change. Production base is `https://my.ripe.net/api/rpki`. T9 must find out the exact ROA field names (`asn`, `prefix`, and `maximalLength` or `maxLength`), any other fields in the response, and whether a test environment exists. Write the confirmed field list here.

Design:

- A ROA has no server ID. Its identity is the triple (asn, prefix, max_length). `id` is `AS64500:192.0.2.0/24:24`; import uses the same format.
- All user fields are RequiresReplace. Update is not possible, so a change is delete plus create.
- `max_length` is optional and computed; it defaults to the prefix length. Set it only when needed: RFC 9319 (BCP 185) advises against a max length longer than the prefix.
- Create sends one `added` entry; delete sends one `deleted` entry; read lists all ROAs and finds the triple. If it is gone, remove the resource from state.
- Publish calls for one account must not run in parallel. Serialise them with a mutex in the RPKI client. Cache the `GET /roas` list for the length of one Terraform operation only if T9 shows the list call is slow or rate-limited.

The RPKI client is a separate package, `internal/rpki`, with the same rules as `internal/ripe` (no Terraform imports, retries, redaction of the key in errors).

### Client (`internal/ripe`)

Base URLs: production `https://rest.db.ripe.net`, TEST `https://rest-test.db.ripe.net` (source `TEST`). Always send and accept `application/json`.

Operations, one object per request:

- Get: `GET {base}/{source}/{type}/{key}?unfiltered`. 404 -> `ErrNotFound`.
- Create: `POST {base}/{source}/{type}`.
- Update: `PUT {base}/{source}/{type}/{key}`.
- Delete: `DELETE {base}/{source}/{type}/{key}?reason=...`.

`key` must be path-escaped. Request and response body:

```json
{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[{"name":"aut-num","value":"AS64500"}]}}]}}
```

The response object has `primary-key.attribute[]` and `attributes.attribute[]` with `name`, `value`, optional `comment`, optional `link`. Errors come in `errormessages.errormessage[]` with `severity`, `text` and `args[].value`; the text has `%s` placeholders that the args fill. Return them as one Go error with all `Error` severity messages.

Authentication, both optional, both may be set:

- `api_key`: HTTP Basic auth. The `Authorization` value is `Basic <key>`, where `<key>` is the Base64 string RIPE shows when the key is made. See https://docs.db.ripe.net/Appendices/Appendix-K--API-Keys.
- `passwords`: list of maintainer passwords, each sent as a `password=` query parameter. This is the older method: the mntner object has an `auth: MD5-PW <hash>` line, and the plain password proves you hold it. It needs no RIPE NCC Access account, so it is the easy way to run acceptance tests against the TEST database. Never log them; redact the query in errors.

Retry on 429 and 5xx with backoff, max 3 tries. Set a `User-Agent` of `terraform-provider-ripe/<version>`.

### Provider configuration

```hcl
provider "ripe" {
  endpoint  = "https://rest-test.db.ripe.net"  # env RIPE_ENDPOINT, default production
  source    = "TEST"                           # env RIPE_SOURCE, default RIPE
  api_key   = "..."                            # env RIPE_API_KEY, sensitive
  passwords = ["..."]                          # env RIPE_PASSWORDS (comma separated), sensitive

  rpki_endpoint = "https://my.ripe.net/api/rpki" # env RIPE_RPKI_ENDPOINT, default production
  rpki_api_key  = "..."                          # env RIPE_RPKI_API_KEY, sensitive
}
```

All settings are optional. A database resource without database credentials fails at apply with a clear error; `ripe_roa` without `rpki_api_key` does the same. Plan and validate do not need credentials.

### Ephemeral credentials

`api_key`, `passwords` and `rpki_api_key` must work with ephemeral values, for example from a Vault ephemeral resource (Terraform 1.10 or later):

```hcl
ephemeral "vault_kv_secret_v2" "ripe" {
  mount = "secret"
  name  = "ripe"
}

provider "ripe" {
  api_key   = ephemeral.vault_kv_secret_v2.ripe.data["api_key"]
  passwords = [ephemeral.vault_kv_secret_v2.ripe.data["password"]]
}
```

Terraform never writes provider configuration to state or plan files, so this needs no special schema flag. It does need these rules:

- Never copy a credential into a resource attribute, private state, a diagnostic or a log. Only the clients in `internal/ripe` and `internal/rpki` hold them, in memory.
- Credentials can be unknown in `ValidateConfig` and sometimes in `Configure` (for example when the ephemeral resource depends on a value that is not known yet). Do not fail on unknown values there. Skip validation of unknown values, and build the client with the known values only. An API call that needs a missing credential fails with a clear error that names the setting.
- Treat `passwords` as a whole: if the list or any element is unknown, treat the whole list as unknown.
- Do not cache credentials between `Configure` calls; Terraform configures the provider again in each phase, and an ephemeral value can differ between plan and apply (for example a short-lived Vault token or a rotated key). Use the values from the current `Configure` call.

### Write-only attributes

The `auth` attribute of `mntner` and `irt` can hold secrets: an `MD5-PW <hash>` line has a password hash. Such a value must not go into state. Terraform 1.11 and later support write-only attributes: Terraform sends them to the provider during apply but never stores them in plan or state, and they accept ephemeral values.

Design, done in `overrides.go` and the generic resource:

- `auth` stays in the schema (coverage rule), but becomes Optional and Sensitive. Use it for lines that are not secret, such as `SSO <email>` or `PGPKEY-<id>`.
- Add `auth_wo`: list(string), Optional, WriteOnly. Use it for secret lines, such as `MD5-PW $1$...`.
- Add `auth_wo_version`: number, Optional. Terraform cannot see a change in a write-only value, so the user changes this number to start an update. A change in it is an in-place update, not a replace.
- Validation: the template says `auth` is MANDATORY, so at least one of `auth` and `auth_wo` must be set. Use a config validator, not Required, because a write-only value can be unknown at validate time.
- On create and update, send `auth` lines first, then `auth_wo` lines. Read `auth_wo` from `req.Config`, not from the plan or state; it is only there. RIPE replaces the whole object on PUT, so every update must send `auth_wo` again, or RIPE removes those lines. Because the value is in the configuration at each apply, this works without storing it.
- On read, the API filters `auth` values (for example `MD5-PW # Filtered`). Keep `auth` from state, do not compare it, and never write a filtered value to state. `auth_wo` is always null in state.
- On import, `auth` is not known. Set it to null and add a warning that tells the user to set `auth` or `auth_wo` in the configuration.

`TestSpecCoverage` allows extra schema attributes only when `overrides.go` lists them as write-only companions (`<name>_wo`, `<name>_wo_version`) of a template attribute. Other new write-only attributes need a decision in this file first.

Tests: unit tests in T3 check that `auth_wo` never reaches state, that it is merged into the PUT body from config, and that a change in `auth_wo_version` plans an update. T5 adds an acceptance test that creates a `ripe_mntner` with `auth_wo` from an ephemeral value.

T4 adds a unit test that configures the provider with unknown `api_key` and `passwords` and gets no error. T5 adds an acceptance test that passes the credentials through `ephemeral` values, using the `echoprovider` from `terraform-plugin-testing` as the ephemeral source, so that it needs no Vault.

## Tasks

Status values: `todo`, `doing`, `done`. Model hint: `sonnet` unless noted.

### T0 scaffold (done, sonnet, deps: none)

Create `go.mod` (`github.com/willhaben/terraform-provider-ripe`), `main.go` (providerserver with address `registry.terraform.io/willhaben/ripe`), an empty provider that builds, `Makefile` (targets `build`, `test`, `testacc`, `generate`, `docs`, `lint`), `.gitignore`, `.golangci.yml`, `terraform-registry-manifest.json` (protocol 6), `.goreleaser.yml` from https://github.com/hashicorp/terraform-provider-scaffolding-framework, and a `LICENSE` (MPL-2.0). Run `git init`. Done when `go build ./...` passes.

T0 decisions: `go.mod` has `go 1.27.4` (installed toolchain). Framework is `terraform-plugin-framework v1.19.0`, `terraform-plugin-go v0.31.0` (for `tfprotov6` in tests). `tfplugindocs` is pinned with a `tool` directive in `go.mod` (no `tools/tools.go`); run it with `go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs`, as `make docs` does. `make docs` passes `--provider-name ripe`. `make templates` is a stub that T2 fills. `main.go` sets `version` through goreleaser ldflags (`-X main.version`); there is no `commit` variable. `golangci-lint` and `goreleaser` are not installed on this machine, so `.golangci.yml` (v2 format) and `.goreleaser.yml` were not run. `provider.New(version)` returns `func() provider.Provider`; the provider type is `ripeProvider` with an empty schema, `Resources()` and `DataSources()` return nil. `.gitkeep` files exist in `internal/ripe`, `internal/rpki`, `internal/gen/templates`, `examples`, `docs`; remove them when real files arrive. Git is initialised on `main` with no commit.

### T1 client (todo, sonnet, deps: T0)

Write `internal/ripe` as described in "Client". Types: `Object{Type, Source string; Attributes []Attribute; PrimaryKey []Attribute}`, `Attribute{Name, Value, Comment string}`. Methods `Get`, `Create`, `Update`, `Delete` with `context.Context`. Unit tests with `httptest.Server` cover: body shape, auth header, password query params, path escaping of `192.0.2.0/24AS64500`, 404 mapping, error message formatting with args, retry on 503, redaction of passwords in errors.

### T2 templates and generator (todo, sonnet, deps: T0)

Fetch each in-scope template with `GET https://rest.db.ripe.net/metadata/templates/{type}` and `Accept: application/json`; save it to `internal/gen/templates/{type}.json`. First check the real JSON shape (expected: `templates.template[0].attributes.attribute[]` with `name`, `requirement`, `cardinality`, `keys`) and write down the real shape here if it differs. Write `internal/gen/main.go` that reads the files and writes `internal/provider/objecttypes_gen.go` with a `var generatedSpecs = []ObjectSpec{...}`, sorted by type, gofmt-ed. Add `//go:generate go run ../gen` in `internal/provider`. Put the `ObjectSpec`/`AttrSpec` types in `internal/provider/spec.go`. Add a `make templates` target that refetches all templates. The generator emits every template attribute; it has no skip list. Unit test: the generator output for `aut-num` has `aut-num` as Required+PrimaryKey and `mnt-by` as Required+Multiple, and for each template the number of generated attributes equals the number of template attributes.

### T3 generic resource (todo, opus, deps: T1, T2)

Model hint opus: this is the core and has the subtle state rules. Write `spec.go` helpers (apply overrides, build schema), `mapping.go` (Terraform values <-> `[]ripe.Attribute`, normalisation and the keep-state-on-equal rule), and `object_resource.go` (Metadata, Schema, Create, Read, Update, Delete, ImportState). The resource stores values in a `map[string]attr.Value` read through `tfsdk` with `path.Root(name)`, because the schema is dynamic and no Go struct per type exists. Read on `ErrNotFound` removes the resource from state. Unit tests in `mapping_test.go` cover the drift rules, comment rebuild, list order, and the AUTO-1 handling. Do the `auth_wo` handling from "Write-only attributes". Write `TestSpecCoverage` as described in "Field coverage"; it builds the real schema of each resource and compares it with the template files.

### T4 provider (todo, sonnet, deps: T1, T3)

Write `provider.go` as described in "Provider configuration" and "Ephemeral credentials", with env fallbacks and validation (endpoint must be https URL). `Resources()` returns one factory per spec in `generatedSpecs` after overrides. Add a test that the provider schema validates (`provider.New` + `providerserver` + `tfprotov6` GetProviderSchema has no diagnostics) and that each resource name matches `^ripe_[a-z0-9_]+$` (lowercase letters, digits and underscores after `ripe_`).

### T9 RPKI client and ripe_roa (todo, sonnet, deps: T4)

First read the RPKI Management API docs (link in "RPKI ROAs") and, if it exists, its OpenAPI or Swagger file. Confirm the endpoints, the exact ROA fields in list and publish bodies, error format and a test environment. Write the confirmed facts into "RPKI ROAs" and stop to report if they break the design there. Then write `internal/rpki` (client with `List` and `Publish(added, deleted)`, mutex around publish, unit tests with `httptest.Server`), `internal/provider/roa_resource.go` as designed, the `rpki_*` provider settings, `TestRoaCoverage`, an example and an import example. Do not call the production RPKI API with publish; acceptance tests for `ripe_roa` run only if the user gives a test environment.

### T5 acceptance tests (todo, sonnet, deps: T4)

Use `terraform-plugin-testing`. Tests run only with `TF_ACC=1` against the TEST database (`RIPE_ENDPOINT=https://rest-test.db.ripe.net`, `RIPE_SOURCE=TEST`, `RIPE_PASSWORDS`, `RIPE_TEST_MNTNER`). First test: create a `ripe_mntner` and `ripe_person`, then `ripe_aut_num`, `ripe_as_set`, `ripe_route`, `ripe_route6`; each with an import step and an update step. Add the ephemeral-credentials test from "Ephemeral credentials". Do not run them; the user runs `make testacc` with their credentials. Report the commands.

### T6 docs and examples (todo, sonnet, deps: T4)

Write `examples/provider/provider.tf` and `examples/resources/ripe_<type>/resource.tf` plus `import.sh` for each type. Write `templates/index.md.tmpl`. Generate `docs/` with `tfplugindocs`. Resource descriptions come from the generator: add a one-sentence `Description` per object type in `overrides.go` (STE wording).

### T7 data source (todo, sonnet, deps: T4, optional)

`data "ripe_object"` with `type` and `key` inputs and a computed `attributes` list of `{name, value, comment}` objects. Reuses the client `Get`.

### T8 CI (todo, sonnet, deps: T0)

Use GitHub Actions. Workflow `test.yml` on push and pull request: `go build`, `go vet`, `golangci-lint`, `go test ./...`, and a check that `go generate ./...` and `make docs` leave no diff. Workflow `release.yml` on tags `v*`: GoReleaser with GPG signing, as in the HashiCorp scaffolding repo. The Terraform Registry needs signed releases; the user must add the secrets `GPG_PRIVATE_KEY` and `PASSPHRASE` and register the public key in the registry. Do not make these secrets yourself.

## Open questions for the user

- Release signing key (T8): who owns the GPG key and the registry account for `willhaben`? Deferred until publishing matters. Until then, T8 writes `release.yml` but nobody pushes a release tag.

Decided: minimum Terraform version is 1.11 for write-only attributes (state it in the docs index; older versions fail only when a write-only attribute is set); keep both `api_key` and `passwords`; license MPL-2.0; no OpenTofu registry yet.
