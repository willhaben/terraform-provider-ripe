# terraform-provider-ripe

A Terraform provider that manages objects in the RIPE Database through the RIPE RESTful API. It uses the Terraform Plugin Framework (`github.com/hashicorp/terraform-plugin-framework`), not SDKv2.

This file is the plan and the rules for agents. Each task in "Tasks" is a unit that one agent can do alone. Do the tasks in dependency order. When you finish a task, set its status to `done`. Write down each decision that later tasks need.

## Rules for agents

- Keep the repository free of files for one agent tool. `AGENTS.md` is the only instruction file: do not add `CLAUDE.md`, `.cursorrules`, `.github/copilot-instructions.md` or similar. Put agent skills in `.agents/skills/<name>/SKILL.md`, not in a tool-specific directory such as `.claude/`.
- Read this whole file before you start a task. Do only the task you got. If the task needs a change to a decision in this file, stop and report it; do not change the design yourself.
- Comments: single-line only, no block or banner comments. Explain why, not what. Skip comments on self-explanatory code. Always describe what a regex matches. Keep comments short. A comment describes the code as it is now. Do not write history in comments (what changed, what was removed, which bug a line fixes, "now" or "previously"); write it in the commit message. Do not keep commented-out code.
- Language for all text you write (docs, README, schema descriptions, error messages, comments, commit messages, PR descriptions, this file): ASD-STE100 Simplified Technical English. Use short sentences, one instruction per sentence, active voice, and the same word for the same thing every time. In docs and descriptions, write prose, not bullet lists.
- Words: say ingress and egress traffic, not incoming or outgoing. Say allowed and blocked, or allowlist and blocklist; never whitelist or blacklist.
- Commit messages: Conventional Commits, for example `feat: add ripe_aut_num`.
- PR descriptions: a `# Why` section with a short paragraph on the concept and motivation, up to 60 words (about 20 is best), with no per-file or per-value detail. Add a `# How` section only when it gives context the diff does not show: at most two paragraphs of up to 60 words each. Put test evidence in `# How`.
- Do not hand-write per-object Go code that the generator (task T2) can produce.
- Every task ends with these checks green: `go generate ./... && go build ./... && go vet ./... && go test ./...`, then `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run`, then `make docs`. After `go generate` and `make docs`, `git status` must show no change that you did not commit; CI fails on it. Do not run acceptance tests (`TF_ACC=1`) unless the task says so.
- Write modern Go for the Go version in `go.mod`. If your tool has the JetBrains Modern Go Guidelines (`use-modern-go` skill or its CLI), check each Go file with it before you edit it, and follow its guidelines. Keep existing `encoding/json` code; use `encoding/json/v2` for new JSON code.
- Use the fake RIPE server in `internal/provider/fake_ripe_test.go` for provider tests. Extend it when a test needs more RIPE behaviour.
- Git workflow: do each task on its own branch from the current `main`, for example `feat/t4-provider-config`. Commit there. Do not push: pushes need a hardware key that only the user has. The reviewer merges the branch into `main`, and the user pushes. There are no pull requests while the user is the only contributor. Use pull requests when other people start to contribute.
- Versions and changelog: the project uses Semantic Versioning and keeps `CHANGELOG.md` in the Keep a Changelog format. The major version stays 0. A new feature or a new RIPE object type increases the minor version. A fix increases the patch version. Changes to docs, tests, CI or this file do not change the version. Each task adds its user-visible changes under `## [Unreleased]` in `CHANGELOG.md`, in the sections `Added`, `Changed`, `Fixed` or `Removed`, in STE. Do not choose a version and do not make tags. The reviewer sets the version, moves the entries under it, and makes an annotated tag `vX.Y.Z` on `main` when the task is merged.
- Never call the production RIPE Database (`rest.db.ripe.net`) from tests or scripts with write methods. Use the TEST database for writes. Read-only GETs to production metadata endpoints are allowed.
- Use the latest released versions of the HashiCorp libraries (`go get ...@latest`).

## Decisions

### Module and layout

This is a Terraform provider. It is published in the public Terraform Registry. Repository: https://github.com/willhaben/terraform-provider-ripe. Go module path: `github.com/willhaben/terraform-provider-ripe`. Registry address: `registry.terraform.io/willhaben/ripe`.

The provider name is `ripe`, not `ripe-db`. So resource types are `ripe_<type>` without a provider alias. Other RIPE NCC APIs (for example RPKI ROAs) can be added later as `ripe_*` resources. The RIPE client stays in this repository under `internal/ripe`, because the provider is its only user. Do not import Terraform packages in it. Then it can move to its own package later.

```
main.go                          provider server entry point
internal/ripe/                   HTTP client for the RIPE REST API, no Terraform imports
internal/rpki/                   HTTP client for the RIPE NCC RPKI API (T9), no Terraform imports
internal/provider/provider.go    provider schema, configure, resource list
internal/provider/object_resource.go   one generic resource implementation for all object types
internal/provider/mapping.go     RIPE attribute list <-> Terraform values, normalisation
internal/provider/objecttypes_gen.go   generated object type specs (T2), do not edit
internal/provider/overrides.go   hand-written spec overrides per object type
internal/provider/spec.go        AttrSpec, ObjectSpec and the schema builder
internal/provider/*_test.go      coverage, mapping and lifecycle tests, fake RIPE server
internal/gen/                    generator program (go:generate)
internal/gen/templates/*.json    committed RIPE metadata templates, input of the generator
examples/, docs/                 tfplugindocs input and output
```

### One generic resource, driven by specs

All RIPE objects have the same shape: an ordered list of `name: value` attributes. So the provider has one generic resource type, `objectResource`. An `ObjectSpec` configures it:

```go
type AttrSpec struct {
    RipeName  string // "mnt-by"
    TfName    string // "mnt_by"
    Required  bool   // MANDATORY in the template
    Multiple  bool   // cardinality MULTIPLE -> list(string), else string
    PrimaryKey bool  // part of the primary key -> RequiresReplace
    Computed  bool   // server-set or server-generated (see below)
    Sensitive bool
    ComputedOnly bool // set by overrides: the user cannot set the value
    AutoKey   bool   // set by overrides: the value accepts AUTO-n
    WriteOnly bool   // set by overrides: adds <name>_wo and <name>_wo_version
}
type ObjectSpec struct {
    RipeType string // "aut-num"
    TfType   string // "ripe_aut_num"
    Attrs    []AttrSpec // in template order; this order is used when the object is written
}
```

The Terraform type name is `ripe_` plus the RIPE type, with `-` replaced by `_`. Attribute names also replace `-` with `_`.

### Object types in scope

Generated resources: `aut-num`, `as-set`, `route`, `route6`, `route-set`, `filter-set`, `peering-set`, `rtr-set`, `inet-rtr`, `inetnum`, `inet6num`, `domain`, `person`, `role`, `mntner`, `organisation`, `irt`, `key-cert`.

Out of scope: `as-block` (RIPE NCC only), `poem`, `poetic-form`.

The hand-written resource is `ripe_roa` (see "RPKI ROAs"). It is not a database object.

### Field coverage

The Terraform schema of a resource must have every attribute that is in the RIPE metadata template of its object type. You cannot skip an attribute. Attributes that the user cannot set (`created`, `last-modified`, and GENERATED attributes) are Computed. Do not leave them out. `source` is the provider-level attribute described in "Schema rules", but it is still in the schema.

A test enforces this rule, not a review. `TestSpecCoverage` in `internal/provider` loads every file in `internal/gen/templates/`. It fails if a template attribute has no matching schema attribute. It also fails if the schema has an attribute (other than `id`) that is not in the template. The test also checks that Required, list or string, and Computed match the template rules. When RIPE adds an attribute, a template refresh (`make templates`) plus `go generate` must be enough to cover it. The test catches a stale spec.

For `ripe_roa`, the same rule applies to the RPKI API request and response schema. The schema has every field of a ROA in the API. `TestRoaCoverage` checks the field list written down in "RPKI ROAs".

### Schema rules

Every resource gets extra attributes besides the generated ones. The first is `id` (computed). It is the primary key string as the API returns it in `primary-key`, for example `AS64500` or `192.0.2.0/24AS64500` for a route. Use it for import. The second is `source` (optional, computed). It defaults to the provider `default_source`. It is RequiresReplace. The last two are `created` and `last_modified` (computed, read-only). They come from the server. Use `UseStateForUnknown` on `created`.

Attribute mapping from the template: MANDATORY -> Required, OPTIONAL/CONDITIONAL/GENERATED -> Optional. The API enforces the CONDITIONAL rules, so the schema does not. GENERATED attributes other than `created`, `last-modified` and `source` are Optional+Computed. Cardinality SINGLE -> `types.String`. Cardinality MULTIPLE -> `types.List` of strings. Use a list, not a set, because RIPE keeps the order. The order matters for `remarks`, `import`, `export` and so on.

Overrides in `overrides.go` are hand-written and small. `person.nic-hdl`, `role.nic-hdl` and `organisation.organisation` are Optional+Computed. So the user can send `AUTO-1`, or leave the value empty and get the server value. If the value is empty on create, send `AUTO-1`. `mntner.auth` and `irt.auth` are Sensitive, with write-only companions. See "Write-only attributes". For `key-cert`, `method`, `owner` and `fingerpr` are GENERATED, so they are Computed only. `organisation.org-type` stays Required, because the template says MANDATORY. Users can set only `OTHER`. RIPE NCC sets the other values, and the API rejects them from users. Do not add a validator for this; show the API error. The `inetnum`/`inet6num` key is a range or prefix. Keep it as a string, RequiresReplace.

### Values and drift

The API can change how a value looks (case, spacing, `AS64500` vs `as64500`, an end-of-line comment split into `comment`). Follow these rules to prevent "Provider produced inconsistent result" and false diffs.

On create and update, write the planned values to state. Take only computed attributes from the response.

On read, rebuild the value of each attribute as `value` + ` # ` + `comment` when the API gives a comment. Normalise it and the prior state value (trim, collapse inner whitespace, lowercase), then compare them. If they are equal, keep the state value. If they are not equal, store the API value. Then real drift shows up.

Multi-valued attributes compare item by item, in order, with the same rule.

### RPKI ROAs (`ripe_roa`)

A ROA (Route Origin Authorisation) is a signed RPKI statement. It says that an AS may announce a prefix up to a maximum length. It is not in the RIPE Database. The RIPE NCC RPKI Management API manages it: https://www.ripe.net/publications/documentation/developer-documentation/rpki-management-api/. That API uses its own API key, made in the LIR Portal. Send the key in the `ncc-api-authorization` header. The `?key=` query parameter is deprecated; do not use it.

Confirmed facts (T9, from https://www.ripe.net/publications/documentation/developer-documentation/rpki-management-api/, read on 2026-12-10; the page links no OpenAPI or Swagger file). Production base is `https://my.ripe.net/api/rpki`. A pilot environment exists at `https://localcert.ripe.net/api/rpki`. The key goes in the header `ncc-api-authorization`, and every endpoint needs it, also `GET`. `GET {base}/roas` answers a bare JSON array. Each item has `asn` (a string such as `AS12654`), `prefix`, `maximalLength` and the read-only counters `_numberOfValidsCaused` and `_numberOfInvalidsCaused`. `POST {base}/roas/publish` takes `{"added": [...], "deleted": [...]}`. Each item has `asn`, `prefix` and `maximalLength`. The page shows `maximalLength` as a number in the list and as a string in the publish example, so the client reads both forms and sends a string. The page does not document the success answer of publish, whether publish is atomic, rate limits or the answer to a duplicate ROA. Error answers are `401` with an empty body for a wrong key, `403` with `{"error": "..."}` when you do not hold the prefix, and `400` with `{"error": "..."}` for bad JSON or an unknown prefix. The API is not available for sponsored (PI or Legacy) resources.

Design:

A ROA has no server ID. Its identity is the triple (asn, prefix, max_length). `id` is `AS64500:192.0.2.0/24:24`. Import uses the same format.

All user fields are RequiresReplace. Update is not possible, so a change is delete plus create.

`max_length` is optional and computed. It defaults to the prefix length. Set it only when needed. RFC 9319 (BCP 185) advises against a max length longer than the prefix.

Create sends one `added` entry. Delete sends one `deleted` entry. Read lists all ROAs and finds the triple. If the triple is gone, remove the resource from state.

Publish calls for one account must not run in parallel. Serialise them with a mutex in the RPKI client. Cache the `GET /roas` list for the length of one Terraform operation only if T9 shows that the list call is slow or rate-limited.

The RPKI client is a separate package, `internal/rpki`. It has the same rules as `internal/ripe` (no Terraform imports, retries, redaction of the key in errors).

### Client (`internal/ripe`)

Base URLs: production `https://rest.db.ripe.net`, TEST `https://rest-test.db.ripe.net` (source `TEST`). Always send and accept `application/json`.

Each request handles one object. The operations are: Get is `GET {base}/{source}/{type}/{key}?unfiltered`, and 404 -> `ErrNotFound`. Create is `POST {base}/{source}/{type}`. Update is `PUT {base}/{source}/{type}/{key}`. Delete is `DELETE {base}/{source}/{type}/{key}?reason=...`.

Path-escape `key`. Request and response body:

```json
{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[{"name":"aut-num","value":"AS64500"}]}}]}}
```

The response object has `primary-key.attribute[]` and `attributes.attribute[]` with `name`, `value`, optional `comment`, optional `link`. Errors come in `errormessages.errormessage[]` with `severity`, `text` and `args[].value`. The text has `%s` placeholders that the args fill. Return all `Error` severity messages as one Go error.

Authentication uses an API key. `passwords` is deprecated, but the client still sends it when it is set.

`api_key` is HTTP Basic auth. The `Authorization` value is `Basic <key>`. `<key>` is the Base64 string that RIPE shows when the key is made. See https://docs.db.ripe.net/Appendices/Appendix-K--API-Keys.

`api_key` needs an `auth: SSO <email>` line in the maintainer for the RIPE NCC Access account of the key.

`passwords` is a list of maintainer passwords. Send each one as a `password=` query parameter. RIPE Database release 1.121 (production on 2026-03-04) removed password authentication for `mntner` and `irt` objects, and the TEST database answers 401 "MD5 hashed password authentication is deprecated". So `passwords` is deprecated: the schema has a `DeprecationMessage`, and a later minor version removes it. Do not use it in docs, examples or acceptance tests. Never log the passwords. Redact the query in errors.

Retry on 429 and 5xx with backoff, max 3 tries. Set a `User-Agent` of `terraform-provider-ripe/<version>`.

### Provider configuration

```hcl
provider "ripe" {
  endpoint  = "https://rest-test.db.ripe.net"  # env RIPE_ENDPOINT, default production
  default_source = "TEST"                      # env RIPE_SOURCE, default RIPE
  api_key   = "..."                            # env RIPE_API_KEY, sensitive
  passwords = ["..."]                          # env RIPE_PASSWORDS (comma separated), sensitive, deprecated

  rpki_endpoint = "https://my.ripe.net/api/rpki" # env RIPE_RPKI_ENDPOINT, default production
  rpki_api_key  = "..."                          # env RIPE_RPKI_API_KEY, sensitive
}
```

All settings are optional. A database resource without database credentials fails at apply with a clear error. `ripe_roa` without `rpki_api_key` also fails with a clear error. Plan and validate do not need credentials.

### Ephemeral credentials

`api_key`, `passwords` and `rpki_api_key` must work with ephemeral values, for example from a Vault ephemeral resource (Terraform 1.10 or later):

```hcl
ephemeral "vault_kv_secret_v2" "ripe" {
  mount = "secret"
  name  = "ripe"
}

provider "ripe" {
  api_key = ephemeral.vault_kv_secret_v2.ripe.data["api_key"]
}
```

Terraform never writes provider configuration to state or plan files. So this needs no special schema flag. It does need the rules below.

Never copy a credential into a resource attribute, private state, a diagnostic or a log. Only the clients in `internal/ripe` and `internal/rpki` hold credentials, in memory.

Credentials can be unknown in `ValidateConfig`. Sometimes they are unknown in `Configure` (for example when the ephemeral resource depends on a value that is not known yet). Do not fail on unknown values there. Skip validation of unknown values. Build the client with the known values only. An API call that needs a missing credential fails with a clear error that names the setting.

Treat `passwords` as a whole. If the list or any element is unknown, treat the whole list as unknown.

Do not cache credentials between `Configure` calls. Terraform configures the provider again in each phase. An ephemeral value can differ between plan and apply (for example a short-lived Vault token or a rotated key). Use the values from the current `Configure` call.

### Write-only attributes

The `auth` attribute of `mntner` and `irt` can hold values that the user does not want in state, for example an `SSO <email>` line with a personal e-mail address. Terraform 1.11 and later support write-only attributes. Terraform sends them to the provider during apply, but never stores them in plan or state. They accept ephemeral values.

The design is done in `overrides.go` and the generic resource.

`auth` stays in the schema (coverage rule), but becomes Optional and Sensitive. Use it for lines that are not secret, such as `SSO <email>` or `PGPKEY-<id>`.

Add `auth_wo`: list(string), Optional, WriteOnly. Use it for lines that must stay out of state.

Add `auth_wo_version`: number, Optional. Terraform cannot see a change in a write-only value. So the user changes this number to start an update. A change in it is an in-place update, not a replace.

Validation: the template says `auth` is MANDATORY. So the user must set at least one of `auth` and `auth_wo`. Use a config validator, not Required, because a write-only value can be unknown at validate time.

On create and update, send `auth` lines first, then `auth_wo` lines. Read `auth_wo` from `req.Config`, not from the plan or state. It is only there. RIPE replaces the whole object on PUT. So every update must send `auth_wo` again, or RIPE removes those lines. The value is in the configuration at each apply. So this works without storing it.

On read, the API filters `auth` values. It returns an `SSO` line as `SSO # Filtered` and a `PGPKEY-<id>` line unfiltered (read-only GETs on `RIPE-NCC-MNT` and `TEST-DBM-MNT`, 2026-12-10). Keep `auth` from state. Do not compare it. Never write a filtered value to state. `auth_wo` is always null in state.

On import, `auth` is not known. Set it to null. Add a warning that tells the user to set `auth` or `auth_wo` in the configuration.

`TestSpecCoverage` allows extra schema attributes only when `overrides.go` lists them as write-only companions (`<name>_wo`, `<name>_wo_version`) of a template attribute. Other new write-only attributes need a decision in this file first.

Tests: unit tests in T3 check three things. `auth_wo` never reaches state. It is merged into the PUT body from config. A change in `auth_wo_version` plans an update. T5 adds an acceptance test that creates a `ripe_mntner` with `auth_wo` from an ephemeral value.

T4 adds a unit test that configures the provider with unknown `api_key` and `passwords` and gets no error. T5 adds an acceptance test that passes the credentials through `ephemeral` values. It uses the `echoprovider` from `terraform-plugin-testing` as the ephemeral source, so it needs no Vault.

## Tasks

Status values: `todo`, `doing`, `done`. Model hint: `sonnet` unless noted.

### T0 scaffold (done, sonnet, deps: none)

Create `go.mod` (`github.com/willhaben/terraform-provider-ripe`), `main.go` (providerserver with address `registry.terraform.io/willhaben/ripe`), an empty provider that builds, `Makefile` (targets `build`, `test`, `testacc`, `generate`, `docs`, `lint`), `.gitignore`, `.golangci.yml`, `terraform-registry-manifest.json` (protocol 6), `.goreleaser.yml` from https://github.com/hashicorp/terraform-provider-scaffolding-framework, and a `LICENSE` (MPL-2.0). Run `git init`. Done when `go build ./...` passes.

T0 decisions: `go.mod` has `go 1.27.4` (installed toolchain). Framework is `terraform-plugin-framework v1.19.0`, `terraform-plugin-go v0.31.0` (for `tfprotov6` in tests). `tfplugindocs` is pinned with a `tool` directive in `go.mod` (no `tools/tools.go`); run it with `go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs`, as `make docs` does. `make docs` passes `--provider-name ripe`. `make templates` is a stub that T2 fills. `main.go` sets `version` through goreleaser ldflags (`-X main.version`); there is no `commit` variable. `goreleaser` is not installed on this machine, so `.goreleaser.yml` was not run. Run golangci-lint with `go run`, as "Rules for agents" says. `provider.New(version)` returns `func() provider.Provider`; the provider type is `ripeProvider` with an empty schema, `Resources()` and `DataSources()` return nil. `.gitkeep` files exist in `internal/rpki` and `examples`; remove each one when real files arrive.

### T1 client (done, sonnet, deps: T0)

Write `internal/ripe` as "Client" describes. Types: `Object{Type, Source string; Attributes []Attribute; PrimaryKey []Attribute}`, `Attribute{Name, Value, Comment string}`. Methods `Get`, `Create`, `Update`, `Delete` with `context.Context`. Unit tests with `httptest.Server` cover these cases: body shape, auth header, password query params, path escaping of `192.0.2.0/24AS64500`, 404 mapping, error message formatting with args, retry on 503, redaction of passwords in errors.

T1 decisions: Build a client with `ripe.New(ripe.Config{BaseURL, Source, APIKey, Passwords, Version, HTTPClient, RetryWait})`. All fields are optional. The defaults are `ripe.ProductionURL`, source `RIPE` and 60 seconds timeout. The methods are `Get(ctx, source, objType, key) (*Object, error)`, `Create(ctx, obj Object) (*Object, error)`, `Update(ctx, key string, obj Object) (*Object, error)` and `Delete(ctx, source, objType, key, reason string) error`. The URL and the request body always name the same source: the `source` argument, or `Object.Source` for `Create` and `Update`. An empty source means the client source from `Config`. `Create`, `Update` and `Delete` return `ripe.ErrNoCredentials` without a request when the client has no API key and no password. `Get` needs no credential. Create and Update return the object from the response, with `PrimaryKey` filled. Use it to get the `id`. `Object.Type` is read from the response `type` field and can be empty if the API omits it. The `link` field of an attribute is dropped. Errors: `ripe.ErrNotFound` and `*ripe.APIError{StatusCode, Method, Path, Messages}`. A 404 answer gives an `*APIError` for which `errors.Is(err, ripe.ErrNotFound)` is true. Use `errors.As` to get the status code. The error text has only `Error` severity messages, and the client drops `Warning` and `Info` messages. Retries are 3 tries in total, for 429, 5xx and transport errors, with a doubling delay from 500 ms. The client has no `Source()` getter. A key with `/` is sent as `%2F`. The production API accepts this for `route` and `inet6num` keys (read-only GET, checked on 2026-12-09).

### T2 templates and generator (done, sonnet, deps: T0)

Fetch each in-scope template with `GET https://rest.db.ripe.net/metadata/templates/{type}` and `Accept: application/json`; save it to `internal/gen/templates/{type}.json`. First check the real JSON shape (expected: `templates.template[0].attributes.attribute[]` with `name`, `requirement`, `cardinality`, `keys`). If the real shape differs, write it down here. Write `internal/gen/main.go`. It reads the files and writes `internal/provider/objecttypes_gen.go` with a `var generatedSpecs = []ObjectSpec{...}`, sorted by type, gofmt-ed. Add `//go:generate go run ../gen` in `internal/provider`. Put the `ObjectSpec`/`AttrSpec` types in `internal/provider/spec.go`. Add a `make templates` target that refetches all templates. The generator emits every template attribute. It has no skip list. Unit test: the generator output for `aut-num` has `aut-num` as Required+PrimaryKey and `mnt-by` as Required+Multiple. For each template, the number of generated attributes equals the number of template attributes.

T2 decisions: The real template shape is the expected one: `templates.template[0]` has `type`, `source.id` and `attributes.attribute[]`. Each attribute has `name`, `requirement`, `cardinality` and an optional `keys` array. The generator reads only these fields. The requirement values are MANDATORY, OPTIONAL, GENERATED and CONDITIONAL. CONDITIONAL is new: 17 attributes have it (for example `org`, `sponsoring-org`, `mnt-lower`, `abuse-c`, `filter`). The generator maps CONDITIONAL like OPTIONAL, so it is not Required. The cardinality values are SINGLE and MULTIPLE. The keys values are PRIMARY_KEY, LOOKUP_KEY and INVERSE_KEY. The generator fails on any other value. Mapping to `AttrSpec`: MANDATORY sets `Required`, GENERATED sets `Computed`, MULTIPLE sets `Multiple`, and PRIMARY_KEY sets `PrimaryKey`. LOOKUP_KEY and INVERSE_KEY are dropped. `Sensitive` is never set by the generator. A GENERATED attribute is not Required, so T3 must make it Optional+Computed as "Schema rules" says, except `created`, `last-modified` and the `key-cert` attributes `method`, `owner` and `fingerpr`, which T3 makes Computed only. Some types have more than one PRIMARY_KEY attribute: `route` and `route6` have `route`/`route6` and `origin`. `person` and `role` have `nic-hdl` as primary key. Every template lists `created` and `last-modified` as GENERATED SINGLE, and `source` as MANDATORY SINGLE, not GENERATED. So the generated spec has `source` as Required. T3 must override it as Optional+Computed, because "Schema rules" makes it the provider-level default. `aut-num` also has a GENERATED `status` attribute. `ObjectSpec.Attrs` keeps template order, and `source`, `created` and `last-modified` are at the end of each list. The generated file is `internal/provider/objecttypes_gen.go`. `generate.go` in `internal/provider` holds the `go:generate` line. `make templates` needs `curl` and `jq`, and waits one second between requests.

### T3 generic resource (done, opus, deps: T1, T2)

Model hint opus: this is the core, and it has the subtle state rules. Write `spec.go` helpers (apply overrides, build schema), `mapping.go` (Terraform values <-> `[]ripe.Attribute`, normalisation and the keep-state-on-equal rule), and `object_resource.go` (Metadata, Schema, Create, Read, Update, Delete, ImportState). The resource stores values in a `map[string]attr.Value` read through `tfsdk` with `path.Root(name)`, because the schema is dynamic and no Go struct per type exists. Read on `ErrNotFound` removes the resource from state. Unit tests in `mapping_test.go` cover the drift rules, comment rebuild, list order, and the AUTO-1 handling. Do the `auth_wo` handling from "Write-only attributes". Write `TestSpecCoverage` as "Field coverage" describes. It builds the real schema of each resource and compares it with the template files.

T3 decisions: `applyOverrides` in `overrides.go` applies the schema rules and the per-type overrides. `objectSpecs()` returns all generated specs with the overrides applied. `AttrSpec` has three more fields that only overrides set: `ComputedOnly` (the user cannot set the value), `AutoKey` (the value accepts `AUTO-n`) and `WriteOnly` (the attribute has `<name>_wo` and `<name>_wo_version` companions). The generator does not set these fields. `ObjectSpec.buildSchema` in `spec.go` makes the schema. `objectResource` in `object_resource.go` is the one resource type, and `newObjectResource(spec)` returns its factory. `id`, `created`, `source`, the auto keys and the Optional+Computed GENERATED attributes (for example `aut-num.status`) use UseStateForUnknown. `last_modified` and the `key-cert` attributes `method`, `owner` and `fingerpr` do not, because an update changes them. They become unknown in the plan, and the provider takes them from the response. Primary key attributes and `source` are RequiresReplace. `auth_wo_version` is an Int64 attribute (Terraform type number).

The provider gives each resource a `*providerData` with the `*ripe.Client` and the default `source`, not a bare client. The reason is that the client has no `Source()` getter, and `ModifyPlan` needs the default. `ModifyPlan` sets `source` to the provider source on create when the configuration does not set it. `Configure` in `provider.go` is minimal: it reads no settings and makes a client with the `ripe.Config` defaults (production URL, source `RIPE`, no credentials). The `ripeProvider.ripeConfig` field replaces these settings in tests. T4 must replace `Configure` with the real settings, environment variables, validation and ephemeral-credential handling. T4 must keep a way for tests to point the provider at a fake server, and must give `providerData.source` the configured source. `Resources()` already returns one factory per spec. Note that the client uses its own source in the URL, but the resource `source` goes into the request body. If a user sets a resource `source` that is not the provider source, the requests can fail. T4 can decide to reject this or to document it.

An `AUTO-n` value in the configuration stays in the state, because Terraform requires that a configured value and the state value are equal. The `id` holds the key from the server. Read keeps an `AUTO-n` state value, and Update sends the `id` in its place. If the user does not set the key, the provider sends `AUTO-1` and stores the key from the server. Recommend this form in the docs. After an import, the state holds the real key, so a configuration with `AUTO-1` plans a replace. The user must then remove `AUTO-1` from the configuration.

The provider sends a value with an end-of-line comment as one value (`value # comment`). The server splits it. Read takes the first API value of a single-valued attribute. An empty list in the configuration stays an empty list when the API has no values. Delete sends the reason `Deleted by terraform-provider-ripe` and ignores a 404 answer. Import sets `id` and the primary key attributes, and Read fills the rest. For `route` and `route6`, import splits the id into the prefix and the origin, and it fails with a clear error when the id has no AS number at the end. Import of `mntner` and `irt` gives a warning that tells the user to set `auth` or `auth_wo`. `ValidateConfig` is hand-written. It fails when both `auth` and `auth_wo` are null or empty, and it skips unknown values. The framework sets write-only values to null in plan and state, and the resource also never writes them.

Tests: `TestSpecCoverage` is in `coverage_test.go`. It builds the real schema of each resource through `Resources()` and checks it against the template files with the rules in "Schema rules". `mapping_test.go` has the unit tests for normalisation, comment rebuild, the keep-state rule, list order, the auto keys, the write-only merge and the route id pattern. `object_resource_test.go` has lifecycle tests with `resource.UnitTest` from `terraform-plugin-testing` v1.16.0. They need no `TF_ACC`. They run against `fakeRIPE` in `fake_ripe_test.go`, an in-memory `httptest` server that normalises values, filters `auth`, makes keys from `AUTO-n`, checks mandatory attributes and returns RIPE-style error messages. T4, T7 and T9 can use the fake server for their tests. The lifecycle tests need a `terraform` binary. `terraform-plugin-testing` uses the binary on `PATH`, or it downloads one when there is none. So CI needs egress traffic to `releases.hashicorp.com`, or T8 adds `hashicorp/setup-terraform`. T6 can add a per-type `Description` field to `typeOverride` and use it in `buildSchema`. Each resource now has a generated docs page in `docs/resources/`.

### T4 provider (done, sonnet, deps: T1, T3)

Write `provider.go` as "Provider configuration" and "Ephemeral credentials" describe, with env fallbacks and validation (endpoint must be https URL). `Resources()` already returns one factory per spec (T3). Add a test that the provider schema validates (`provider.New` + `providerserver` + `tfprotov6` GetProviderSchema has no diagnostics) and that each resource name matches `^ripe_[a-z0-9_]+$` (lowercase letters, digits and underscores after `ripe_`).

T4 must also fix these open points from T3. First, the client puts its own source in the URL, but a resource can set another `source` in the body. Change the client so that `Get`, `Create`, `Update` and `Delete` use the source of the object or call, and the URL and the body always name the same source. Add a test for a resource whose `source` differs from the provider `default_source`. Second, replace the minimal `Configure` from T3. Keep the `ripeConfig` hook so that tests can point the provider at the fake server. Third, the lifecycle tests need a `terraform` binary. Add `hashicorp/setup-terraform`, pinned to a commit SHA, to the test job in `.github/workflows/test.yml`.

T4 decisions: The provider settings are `endpoint`, `default_source`, `api_key` (sensitive), and `passwords` (sensitive list of strings). The environment variables are `RIPE_ENDPOINT`, `RIPE_SOURCE`, `RIPE_API_KEY` and `RIPE_PASSWORDS` (comma separated, empty items dropped). A value in the configuration wins over the environment, and the environment wins over the defaults (production URL, source `RIPE`). `resolveSettings` in `provider.go` does this. It is a pure function, so unit tests call it with a fake environment. `ValidateConfig` and `resolveSettings` both reject an endpoint that is not an https URL, has a user name or password, or has a query or fragment. The error text never repeats the URL. `Configure` reads the current values on each call and keeps nothing. An unknown `api_key` or `passwords` (or any unknown element of `passwords`) gives a client without that credential and no error. An unknown `endpoint` or `default_source` does not fall back to a default, because the call could reach the wrong database. It sets `providerData.unknown`, and every resource call then fails with an error that names the setting. The credential check lives in the client: `Create`, `Update` and `Delete` return `ripe.ErrNoCredentials`, and its text names `api_key`, `passwords`, `RIPE_API_KEY` and `RIPE_PASSWORDS`. `Get` works without credentials, so reads of public objects and `terraform plan` need none. T9 must build its RPKI client with the same pattern. Tests point the provider at a fake server with `ripeConfig`: each field that it sets (`BaseURL`, `Source`, `APIKey`, `Passwords`, `HTTPClient`, `RetryWait`) replaces the resolved value. `fakeRIPE.factories()` sets the source `TEST` and the password `secret`. `fakeRIPE.factoriesWith(ripe.Config{...})` sets only the fields that you give, so a test can use a `provider` block and the environment. `fakeRIPE` now serves the sources `TEST` and `TEST-NONAUTH`, and it rejects a request whose body source differs from the URL source. A resource uses its own `source` attribute for `Get`, `Create`, `Update` and `Delete`. After an import the state has no source, so Read uses the provider source. To import an object of another source, set `default_source` to it. The provider setting is named `default_source`, not `source`, because Terraform reserves the argument name `source` in a `provider` block. The environment variable stays `RIPE_SOURCE`, and the resource attribute stays `source`. `TestProviderDefaultSourceInBlockLifecycle` sets `default_source` in a `provider` block, so the reserved name cannot come back.

### T9 RPKI client and ripe_roa (done, sonnet, deps: T4)

First read the RPKI Management API docs (link in "RPKI ROAs"). If it exists, also read its OpenAPI or Swagger file. Confirm the endpoints, the exact ROA fields in list and publish bodies, the error format and a test environment. Write the confirmed facts into "RPKI ROAs". If they break the design there, stop and report. Then write `internal/rpki` (client with `List` and `Publish(added, deleted)`, mutex around publish, unit tests with `httptest.Server`), `internal/provider/roa_resource.go` as designed, the `rpki_*` provider settings, `TestRoaCoverage`, an example and an import example. Do not call the production RPKI API with publish. Acceptance tests for `ripe_roa` run only if the user gives a test environment.

T9 decisions: The confirmed API facts are in "RPKI ROAs"; they match the design, so the design did not change. `internal/rpki` has `rpki.New(rpki.Config{BaseURL, APIKey, Version, HTTPClient, RetryWait})`, `List(ctx) ([]ROA, error)` and `Publish(ctx, added, deleted []ROA) error`. A mutex in the client serialises `Publish`. Retries are 3 tries in total for 429, 5xx and transport errors. The key is redacted in errors. `rpki.ErrNoCredentials` is returned by `List` and `Publish` when the key is empty, because the API needs the key for reads too. Its text names `rpki_api_key` and `RIPE_RPKI_API_KEY`. So a `terraform plan` that refreshes a `ripe_roa` also needs the key. The provider settings are `rpki_endpoint` and `rpki_api_key` (sensitive), with the environment variables `RIPE_RPKI_ENDPOINT` and `RIPE_RPKI_API_KEY`. `resolveSettings` handles them like the database settings. An unknown `rpki_api_key` gives a client without a key. An unknown `rpki_endpoint` sets `providerData.rpkiUnknown`, and every `ripe_roa` call then fails. Tests use the `rpkiConfig` field of `ripeProvider`, as `ripeConfig` works for the database client, and `fakeRPKI` in `fake_rpki_test.go`. `ripe_roa` has the attributes `id`, `asn`, `prefix`, `max_length`, `number_of_valids_caused` and `number_of_invalids_caused`. The two counters are computed and the API changes them over time, so they are not part of the identity. `asn` must have the form `AS64496` with upper case letters, and `prefix` must be in canonical form with no host bits. A validator checks both, so the state value always equals the API value. `max_length` defaults to the prefix length in `ModifyPlan`, and it must be between the prefix length and the address length. A change of `max_length`, also back to the default, replaces the ROA. Create fails with an error when the triple already exists, and the error tells the user to import it. Delete does nothing when the triple is gone. The publish call for create sends `maximalLength` as a string. If RIPE rejects this in the pilot, change `publishROA` in `internal/rpki/client.go` to a number. For T10: the import id is `AS64496:192.0.2.0/24:24`. IPv6 ids hold more colons, for example `AS64496:2001:db8::/32:48`, and import splits at the first and the last colon. To find the ROAs to import, a user lists them with `GET {rpki_endpoint}/roas` and the header `ncc-api-authorization`, and builds one `import` block per item from `asn`, `prefix` and `maximalLength`. The acceptance test `TestAccRoa` runs against the pilot only with `TF_ACC=1`, `RIPE_RPKI_ENDPOINT`, `RIPE_RPKI_API_KEY` and `RIPE_TEST_ROA_PREFIX`, and nobody has run it. For the T6 index page: describe the settings `rpki_endpoint` and `rpki_api_key`, say that `ripe_roa` needs a key from the LIR Portal for each call, mention the pilot URL, and say that a ROA cannot change in place.

### T5 acceptance tests (done, sonnet, deps: T4)

Use `terraform-plugin-testing`. Tests run only with `TF_ACC=1`, against the TEST database (`RIPE_ENDPOINT=https://rest-test.db.ripe.net`, `RIPE_SOURCE=TEST`, `RIPE_API_KEY`, `RIPE_TEST_MNTNER`). First test: create a `ripe_mntner` and `ripe_person`, then `ripe_aut_num`, `ripe_as_set`, `ripe_route`, `ripe_route6`. Give each an import step and an update step. Add the ephemeral-credentials test from "Ephemeral credentials". Do not run the tests. The user runs `make testacc` with their credentials. Report the commands.

T5 decisions: The tests are in `internal/provider/object_resource_acc_test.go` (tests) and `internal/provider/acceptance_acc_test.go` (helpers). They use `resource.Test`, so they skip unless `TF_ACC=1`. `accPreCheck` fails the test when `RIPE_ENDPOINT` is not `https://rest-test.db.ripe.net` or `RIPE_SOURCE` is not `TEST`, so the tests can never write to production. The test configurations have no `endpoint` of their own, except the ephemeral test, which sets the TEST values in its `provider` block. `CheckDestroy` uses read-only GETs to the TEST database. The tests are `TestAccMntner`, `TestAccMntnerFilteredAuth`, `TestAccPerson`, `TestAccAsSet`, `TestAccAutNum`, `TestAccRoute`, `TestAccRoute6`, `TestAccMntnerAuthWriteOnlyEphemeral` and `TestAccProviderEphemeralCredentials`. Each has a create step, an update step and an import step with `ImportStateVerify`, except the two that test one behaviour only. They check the three behaviours that the fake server only assumed: the end-of-line comment split (`TestAccPerson`, `remarks` with `# comment`), `AUTO-1` keys (`TestAccPerson`), and filtered `auth` values (`TestAccMntnerFilteredAuth`, with an empty plan after the refresh). The import steps ignore `auth` and `auth_wo_version` of a maintainer, because RIPE never returns auth lines and a write-only value is never in the state. Each test makes its own maintainer with a random name (`TFACC-<random>-MNT`), then a person and the other objects, which all reference the maintainer. So Terraform destroys the objects in dependency order. The ephemeral source is a small test-only provider, `ripetest`, with the ephemeral resource `ripetest_secret` that reads an environment variable. The `echoprovider` of `terraform-plugin-testing` is only a sink for ephemeral values, so it cannot make one. The tests that use write-only attributes need Terraform 1.11 or later and skip on an older version.

The TEST database facts, from https://docs.db.ripe.net (Appendix J and "TEST Database"): the database is deleted and reset every day at midnight UTC, so the tests make all objects and keep none. A user can authenticate as any maintainer with a RIPE NCC Access account. Passwords do not work since release 1.121. A new maintainer that has itself in `mnt-by` and an `SSO` line for the account of the API key authorises itself with the key. The root AS block and the large address blocks have the maintainer `TEST-DBM-MNT`, so `aut-num`, `route` and `route6` objects need the credentials of the parent space.

The authorisation rules, from https://docs.db.ripe.net/Authorisation/Authorisation-Model and https://docs.db.ripe.net/Authorisation/Security-of-Data-Using-Authorisation (read on 2026-12-10). Every new object needs at least one `mnt-by`, and one of these maintainers must authorise the create. A modify or delete needs a maintainer from `mnt-by` of the old object. On create only, RIPE also checks a parent. For an `aut-num`, the parent is the as-block. For an `inetnum` or `inet6num`, the parent is the less specific object. For a hierarchical name such as `AS64496:AS-EXAMPLE`, the parent is the part before the last colon. RIPE uses the `mnt-lower` of the parent, or its `mnt-by` when it has no `mnt-lower`. For a `route` or `route6`, RIPE takes the first match of an exact route, a less specific route, an exact inetnum and a less specific inetnum. It uses `mnt-routes`, then `mnt-lower`, then `mnt-by` of that object. RIPE does not check the origin AS, and the origin aut-num need not exist. An `org` reference needs a maintainer from `mnt-ref` of the organisation, with no fallback to `mnt-by`. Over the REST API, only API keys and client certificates authenticate. An `SSO` line authenticates updates in the web UI, and it links an API key to the maintainer. The REST API does not accept PGP or X.509 signed updates.

What the user must prepare. Make an API key of the type `Maintainer` in the TEST web UI, https://apps-test.db.ripe.net/db-web-ui/api-keys, with no maintainer limit (see Appendix K). A key from the production web UI gives 401 on the TEST database (checked on 2026-12-10). A key from the LIR Portal is a different kind of key and does not work for the database. Use the Base64 value of the `Authorization: Basic` header. The tests put the line `SSO <email>` of this account in each test maintainer. Find the nic-hdl of one person or role that exists in the TEST database, for example with `whois -h whois-test.ripe.net JS1-TEST`; it is the `admin_c` of the test maintainers. A read-only GET on 2026-12-10 showed that `JS1-TEST` and `TEST-DBM-MNT` exist. Then export these variables:

```
export RIPE_ENDPOINT=https://rest-test.db.ripe.net
export RIPE_SOURCE=TEST
export RIPE_API_KEY='<Base64 key>'
export RIPE_TEST_AUTH='SSO <email of the account>'
export RIPE_TEST_CONTACT=JS1-TEST
```

These run the maintainer, person and ephemeral tests: `make testacc`, or `TF_ACC=1 go test ./internal/provider -run 'TestAcc' -v -timeout 30m`. The `as-set` and `aut-num` tests skip unless `RIPE_TEST_RESOURCE_AUTH=1`. Set it only when the API key authorises the parent AS block, for example when its account is in an `SSO` line of the maintainer of your AS block. The route tests skip unless `RIPE_TEST_PREFIX4` or `RIPE_TEST_PREFIX6` is set, to a prefix that the API key authorises in the TEST database (the example in Appendix J makes an inetnum and a route in it). They use the random private AS number as origin and do not make an aut-num, because RIPE does not check the origin. The aut-num tests use a random private AS number from 4200000000 to 4294967294. The ephemeral credentials test passes `RIPE_API_KEY` as an ephemeral value. The write-only tests send `RIPE_TEST_AUTH` in `auth_wo` and check that it never reaches the state. The variable `RIPE_TEST_MNTNER` from the plan is not used, because the database reset removes a fixed maintainer every day.

Results of the first run against the TEST database on 2026-12-10. The maintainer, filtered auth, person, write-only and ephemeral credentials tests pass with a key from the TEST web UI. So the TEST database accepts a new maintainer whose `SSO` line is only in `auth_wo`, and the key authorises it. RIPE accepts only hierarchical names for a new `as-set` (`AS<n>:AS-<name>`), and the parent aut-num must exist. So `TestAccAsSet` makes an aut-num with the random private AS number first, uses it as the prefix, and needs `RIPE_TEST_RESOURCE_AUTH=1` like the aut-num tests. These points are still uncertain, because the `as-set`, `aut-num` and route tests did not run. First, which prefixes and AS numbers the user can authorise. Second, whether `ImportStateVerify` finds a difference in an attribute that RIPE rewrites in an `as-set`, `aut-num` or `route`. If so, add the attribute to `ImportStateVerifyIgnore` with a one-line reason. Third, whether RIPE accepts `AS64500` as a member of an `as-set` when no such aut-num exists.

### T6 docs and examples (done, sonnet, deps: T4)

Write `examples/provider/provider.tf` and `examples/resources/ripe_<type>/resource.tf` plus `import.sh` for each type. Write `templates/index.md.tmpl`. Generate `docs/` with `tfplugindocs`. Resource descriptions come from the generator. Add a one-sentence `Description` per object type in `overrides.go` (STE wording).

T6 decisions: Each resource has a folder `examples/resources/ripe_<type>/` with `resource.tf`, `import.sh` and `import-by-string-id.tf`. The last file is an `import` block, which tfplugindocs v0.25 shows in the docs. `examples/provider/provider.tf` is the provider example. The ephemeral Vault example is in `templates/index.md.tmpl`, because tfplugindocs reads only one provider example. The examples use documentation values only (AS64496, `192.0.2.0/24`, `198.51.100.0/24`, `2001:db8::/32`, `example.net`) and the placeholder handles `EXAMPLE-MNT` and `AA1-RIPE`. The person, role and organisation examples do not set the key attribute. The mntner and irt examples take the secret `auth` line from an ephemeral variable and send it with `auth_wo`. The resource description is `descriptions` in `overrides.go`. `applyOverrides` copies it into `ObjectSpec.Description`, and `buildSchema` uses it. A new object type needs an entry in `descriptions`, an example folder and a check that the example uses valid attribute names. T9 must add `examples/resources/ripe_roa/` in the same layout, a section for `rpki_*` settings in `templates/index.md.tmpl`, and the RPKI settings in `examples/provider/provider.tf`. T10 writes `templates/guides/import.md.tmpl`. The provider page already has the sections Authentication, TEST database, Ephemeral credentials, Write-only attributes, Sources and Object keys, and the guide can link to them.

### T7 data source (done, sonnet, deps: T4, optional)

`data "ripe_object"` with `type` and `key` inputs and a computed `attributes` list of `{name, value, comment}` objects. Reuses the client `Get`.

T7 decisions: The data source is in `internal/provider/object_data_source.go`. The inputs are `type` and `key` (both required) and `source` (optional and computed, default is the provider `default_source`). The data source accepts any non-empty `type`, not only the 18 types with a resource, so users can read types such as `as-block`. An unknown type gives the API error. The computed values are `id` and `primary_key` (both the primary key as the API returns it, or `key` when the API sends none) and `attributes`, an ordered list of objects with `name`, `value` and `comment`. `comment` is an empty string when the value has no comment. The data source shows filtered values as the API returns them. It uses the client `Get` with `unfiltered`. A missing object is an error, not an empty result. The data source needs no credentials. `Configure` in `provider.go` now also sets `DataSourceData`. `fakeRIPE.seed` puts an object in the fake server without a resource.

### T8 CI (done, sonnet, deps: T0)

Use GitHub Actions. Workflow `test.yml` runs on push and pull request. It runs `go build`, `go vet`, `golangci-lint` and `go test ./...`. It also checks that `go generate ./...` and `make docs` leave no diff. Workflow `release.yml` runs on tags `v*`. It runs GoReleaser with GPG signing, as in the HashiCorp scaffolding repo. The Terraform Registry needs signed releases. The user must add the secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`, and register the public key in the registry. Do not make these secrets yourself.

T8 decisions: Every third-party action is pinned to a full commit SHA with a version comment: `actions/checkout` v7.0.1, `actions/setup-go` v7.1.0, `golangci/golangci-lint-action` v9.3.0 (golangci-lint `v2.16.0` with `install-mode: goinstall`, because a prebuilt binary rejects modules for a newer Go version), `hashicorp/setup-terraform` v4.0.1 (test job, `terraform_wrapper: false`), `crazy-max/ghaction-import-gpg` v7.1.0, `goreleaser/goreleaser-action` v7.3.0. Dependabot updates the pins each week. `test.yml` has the permission `contents: read`, and `release.yml` has `contents: write`. CI does not run acceptance tests. The `generated` job runs `go generate ./...` and `make docs`. It fails when `git status --porcelain` shows any change, also new files. So `docs/index.md` is committed, and each docs change must be committed. Before the first release, the user must add the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`, and add the public key to the Terraform Registry account. The signing key question below stays open.

### T10 import guide (done, sonnet, deps: T4, T6, T9)

Write a guide that tells users how to bring existing RIPE Database objects and ROAs under Terraform control. Put it in `templates/guides/import.md.tmpl`, so that `make docs` writes `docs/guides/import.md`. Write it in STE prose, with short HCL and shell examples.

The guide must cover these points. Use `import` blocks (Terraform 1.5 or later) as the main method, and `terraform import` only as an alternative. Show `terraform plan -generate-config-out=generated.tf` to write the configuration, and tell the user to review and clean the output. Give the import ID format for each resource type in one table: the primary key as the RIPE API returns it, for example `AS64500`, `192.0.2.0/24AS64500` for `route` and `route6`, the `nic-hdl` for `person` and `role`, and `AS64500:192.0.2.0/24:24` for `ripe_roa`. Explain how to find the objects to import: an inverse query on `mnt-by` with the read-only RIPE search API (`GET https://rest.db.ripe.net/search?inverse-attribute=mnt-by&query-string=<MNTNER>&type-filter=<type>`), and a small shell example with `curl` and `jq` that prints one `import` block per object. Explain the caveats: RIPE never returns `auth` values, so after the import of a `ripe_mntner` or `ripe_irt` the user must write `auth` or `auth_wo` by hand before the first apply; do not use `AUTO-1` in an imported configuration, because it plans a replace; import dependent objects in a safe order (`mntner`, then `person` and `role`, then the others); and run `terraform plan` until it shows no changes before any apply.

Test the guide. Add a lifecycle test with the fake RIPE server that imports an object with an `import` block and checks that `-generate-config-out` gives a configuration that plans with no changes, or record in "T10 decisions" which attributes the user must edit. Run the shell example once against production with read-only GETs on a public maintainer, for example `RIPE-NCC-HM-MNT`, and limit it to a few objects.

T10 decisions: The guide is `templates/guides/import.md.tmpl`. tfplugindocs v0.25 renders it to `docs/guides/import.md` and needs only the frontmatter keys `page_title`, `subcategory` and `description`. The subcategory is `Guides`. The provider page links to it with `guides/import`. The search API request is `GET https://rest.db.ripe.net/search?inverse-attribute=mnt-by&query-string=<MNTNER>&type-filter=<type>&source=<source>&flags=no-referenced&flags=no-irt&limit=<n>&offset=<n>`, checked with read-only GETs on `RIPE-NCC-HM-MNT` on 2026-12-10. Without `no-referenced`, the answer also holds referenced objects of other types, and `limit` counts them. The answer is JSON with `objects.object[]`, and each item has `type` and `primary-key.attribute[]`. The import ID is the `value` items of `primary-key` joined with no separator. For a `route`, the key has the attributes `route` and `origin`, and the ID is `192.0.2.0/24AS51810`. A search with no result gives the status 404 and an `errormessages` body. `limit` and `offset` page as expected. The shell example in the guide handled all these cases against production. The ROA listing in the guide is not tested against the RPKI API, because there is no public way to call it. It follows the facts in "RPKI ROAs" and the unit tests of `internal/rpki`, and `jq` ran on a sample answer. The `mock_provider` example ran with `terraform test` against a local build. `import_guide_test.go` starts the provider in the test process with `tf6server.WithDebug`, and runs the real `terraform` binary with `terraform-exec` and a reattach config. This is needed because `resource.UnitTest` does not give the generated file back, and it does not plan the generated file again. `TestImportGuideGenerateConfig` imports an `aut-num`, a `route` and a `person` with `import` blocks, plans with `-generate-config-out`, and plans a second time with `generated.tf`. Both plans show only no-op imports. So the generated configuration needs no edit to plan with no change. The user should still delete the `null` lines, and remove `source` when it equals `default_source`. The generated file has no `id`, `created` or `last_modified`. `TestImportGuideMntnerNeedsAuth` shows that the generated `ripe_mntner` fails with the mandatory `auth` error, so the user must add `auth` or `auth_wo`. Both tests skip when the `terraform` binary is not on `PATH`. The test makes `terraform-exec`, `terraform-json` and `go-plugin` direct dependencies in `go.mod`.

### T11 example test in Go (done, sonnet, deps: T6, T9)

Replace `scripts/validate-examples.sh` with a Go test, so that `go test ./...` checks the examples and the repository needs no shell script for it. The script runs `terraform fmt -check` and `terraform validate` on every example against a local build of the provider. The Go test must check the same things, and more if it is cheap.

Write `TestExamples` in `internal/provider/examples_test.go`. It finds every folder below `examples/provider`, `examples/resources` and `examples/data-sources`, and runs one subtest per folder. For each folder, it loads all `.tf` files and runs them with `resource.UnitTest` from `terraform-plugin-testing` against the fake RIPE server and the fake RPKI server. Use the `ripeConfig` and `rpkiConfig` hooks, so that the endpoints in `examples/provider/provider.tf` do not matter. Give values to the example variables with `ConfigVariables`. Seed the fake servers with the objects that the `import` blocks need, or make the fake servers answer any key. Use a plan-only step: the test proves that Terraform accepts the configuration, and that the import blocks and the provider calls work. Write down in "T11 decisions" what the test does not check that the script checked, if anything.

Check the formatting in Go, without the `terraform` binary for this part: format each file with `hclwrite.Format` from `github.com/hashicorp/hcl/v2/hclwrite`, and fail when the result differs from the file. Name the file in the error.

Then remove `scripts/validate-examples.sh` and the `scripts/` folder if it is empty, the `examples` target in the `Makefile`, and the `make examples` step in `.github/workflows/test.yml`. Update the checks in "Rules for agents", so that they no longer name `make examples`. Prove the test with one broken example (for example a string where the schema wants a list, as in the `country` bug that the script found) and one badly formatted file; do not commit them. Tests only, so add no `CHANGELOG.md` entry.

T11 decisions: `TestExamples` has one subtest per example folder. Each subtest parses every `.tf` file with `hclsyntax` and fails when `hclwrite.Format` changes a file. The subtest then runs a plan-only step with `ConfigDirectory`, against `fakeRIPE` and `fakeRPKI`, through the `ripeConfig` and `rpkiConfig` hooks. The test seeds the fake servers from the example itself: it reads each `import` block and each `ripe_object` data source, and it stores a minimal object for each. A new resource type needs no change in the test. An import id or a data source key that is not a constant string, an import block for an unknown type, or a data source other than `ripe_object` fails the test, so a new example never skips. Each variable of an example gets the value `example-value` through `ConfigVariables`. The step is on the step level, because `provider.tf` has a provider block. All examples except `provider` must plan a change, so an example without an effect fails too. The test needs a `terraform` binary, like the other lifecycle tests, and takes about 8 seconds. The test checks the plan, as `terraform validate` did, and more: the provider runs the import reads and the data source read. It does not check the example files that are not `.tf` (`import.sh`). The script checked the provider with a binary build and `dev_overrides`; the test uses the in-process provider. The script also ran `terraform fmt`; `hclwrite.Format` gives the same result for these files. `go.mod` now lists `github.com/hashicorp/hcl/v2` as a direct dependency. No example needed a fix.

### T12 typed data sources that mirror the resources (done, sonnet, deps: T9, T11)

Each resource gets a data source with the same name and the same attributes, for example `data "ripe_aut_num"` for `resource "ripe_aut_num"`. This is the usual Terraform pattern. Users then read an object with typed attributes (`data.ripe_aut_num.x.as_name`) instead of searching the list of `data.ripe_object`. Keep `ripe_object` for object types without a resource, for example `as-block`.

Build the data sources from the same specs as the resources (`objectSpecs()`), with one generic implementation, as `objectResource` does. Do not hand-write a data source per type. The primary key attributes are the inputs: Required, or for `person`, `role` and `organisation` the key (`nic_hdl`, `organisation`). For `route` and `route6`, both `route`/`route6` and `origin` are Required. `source` is Optional and defaults to `default_source`. All other attributes are Computed, with the same type (string or list of strings) and the same Sensitive flag as in the resource. Write-only companions (`auth_wo`, `auth_wo_version`) do not exist in data sources, because a data source cannot send values. `auth` holds the values as the API returns them (filtered), and its description says so. Read uses the client `Get` and needs no credentials. A missing object is an error.

For `ripe_roa`, add `data "ripe_roa"` with `asn` and `prefix` as Required inputs and `max_length` as Optional. If `max_length` is not set, the data source finds the ROA with `max_length` equal to the prefix length. It returns `id` and the counters. It needs `rpki_api_key`, as the resource does.

Enforce the mirror with a test. `TestDataSourceMirrorsResource` builds the schema of each resource and of its data source. It fails if the attribute names differ (other than the write-only companions), if a type or the Sensitive flag differs, or if a resource has no data source. A new object type then gets its data source automatically, and the test catches a stale or missing one.

Add tests with the fake servers: read an object, a route with its two-part key, a person by `nic_hdl`, another source, not found, without credentials, and `data "ripe_roa"` with and without `max_length`. Add one example per data source in `examples/data-sources/ripe_<type>/data-source.tf`, so that `TestExamples` (T11) checks it, and regenerate the docs. Add a one-sentence STE description per data source from the `descriptions` map. Add an entry under `## [Unreleased]` → `### Added` in `CHANGELOG.md`. This is a new feature, so the reviewer releases it as a new minor version.

T12 decisions: `typedDataSource` in `typed_data_source.go` is the one generic data source for all object types. `ObjectSpec.buildDataSourceSchema` makes its schema from the same specs as the resource. Each primary key attribute is Required (also `nic_hdl` and `organisation`), `source` is Optional and Computed, and all other attributes are Computed with the type and Sensitive flag of the resource. The data source has no write-only companions. Read joins the primary key values to the key, so `route` and `origin` give `192.0.2.0/24AS64496`. It stores the API values as they are, with `value # comment` rebuilt, because there is no prior state; the input attributes keep the value of the configuration. `ripeClient` and `rpkiClient` hold the client checks that the resources and data sources share. `roaDataSource` in `roa_data_source.go` takes `asn` and `prefix`, and an optional `max_length` that defaults to the prefix length; a missing ROA is an error. `TestDataSourceMirrorsResource` checks the names, types and Sensitive flags of each resource against its data source, and the same for `ripe_roa`. `TestExamples` seeds typed data sources from the primary key attributes in the example, and still fails for a data source without a seed rule. The examples use `id` as output, because an output with a null value does not make a plan change.

## Open questions for the user

Release signing key (T8): who owns the GPG key and the registry account for `willhaben`? This is deferred until publishing matters. Version tags exist already. `release.yml` runs only when the repository variable `RELEASES_ENABLED` is `true`, so a tag push does not publish a release before then. The tags `v0.1.0` and `v0.1.1` exist only in the user's local clone. Their commits have a `release.yml` without this guard, so a push of these tags starts two release runs that fail. The user pushes them later. Until then, the `CHANGELOG.md` compare links for `0.1.0`, `0.1.1` and `0.2.0` do not work. Do not delete or move these tags.

Decided: the minimum Terraform version is 1.11 for write-only attributes. State it in the docs index. Older versions fail only when a write-only attribute is set. `passwords` is deprecated because RIPE removed password authentication; remove it in a later minor version. The license is MPL-2.0. There is no OpenTofu registry yet.
