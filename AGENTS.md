# terraform-provider-ripe

A Terraform provider for the RIPE Database REST API and the RIPE NCC RPKI Management API. It uses the Terraform Plugin Framework, not SDKv2. The module is `github.com/willhaben/terraform-provider-ripe`. The registry address is `registry.terraform.io/willhaben/ripe`. The license is MPL-2.0. The minimum Terraform version is 1.11, for write-only attributes.

## Rules for agents

Read this file before you change the repository. If a change needs a different decision in this file, stop and report it.

`AGENTS.md` is the only instruction file. Do not add files for one agent tool, such as `CLAUDE.md` or `.cursorrules`. Put skills in `.agents/skills/<name>/SKILL.md`.

Write all text in ASD-STE100 Simplified Technical English. This includes docs, schema descriptions, errors, comments, commit messages and this file. Use short sentences, active voice and one instruction per sentence. Use the same word for the same thing. In docs and descriptions, write prose, not bullet lists. Say ingress and egress traffic, not incoming or outgoing. Say allowed and blocked, or allowlist and blocklist.

Comments are single-line. They explain why, not what. Skip comments on self-explanatory code. Always describe what a regex matches. A comment describes the code as it is now. Write history in the commit message, not in a comment. Do not keep commented-out code.

Write modern Go for the version in `go.mod`. If your tool has the JetBrains Modern Go Guidelines (`use-modern-go`), check each Go file with it before you edit it. Check each changed Go file with it again as the last step before the commit. Keep existing `encoding/json` code. Use `encoding/json/v2` for new JSON code. Use the latest HashiCorp libraries. Do not hand-write per-type code that the generator can make.

Before each commit, run `go generate ./... && go build ./... && go vet ./... && go test ./...`. Then run `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run` and `make docs`. After that, `git status` must show no uncommitted change, because CI fails on it. Do not run acceptance tests (`TF_ACC=1`). The user runs them.

Test with the fake servers `fakeRIPE` in `internal/provider/fake_ripe_test.go` and `fakeRPKI` in `fake_rpki_test.go`. Extend them when a test needs more API behaviour. The fields `ripeConfig` and `rpkiConfig` of `ripeProvider` point the provider at them. Lifecycle tests need a `terraform` binary.

Never send a write request to the production RIPE Database (`rest.db.ripe.net`) or the production RPKI API. Read-only GETs to production are allowed.

Make a branch from `main` for each change and commit there. Do not push. Pushes need a hardware key that only the user has. Commit messages use Conventional Commits, for example `feat: add ripe_aut_num`. A PR description has a `# Why` section of up to 60 words (about 20 is best), with no per-file detail. Add a `# How` section only for context that the diff does not show, at most two paragraphs of up to 60 words. Put test evidence in `# How`.

The project uses Semantic Versioning with major version 0. A new feature or object type increases the minor version. A fix increases the patch version. Changes to docs, tests, CI or this file do not change the version. Add user-visible changes under `## [Unreleased]` in `CHANGELOG.md` (Keep a Changelog, sections `Added`, `Changed`, `Fixed`, `Removed`). Do not choose a version and do not make tags. The reviewer makes the commit `chore: release X.Y.Z` and an annotated tag `vX.Y.Z`. Push only `main` and the new tag. Never push with `--tags`.

## Layout

```
main.go                       provider server entry point
internal/ripe/                RIPE Database client, no Terraform imports
internal/rpki/                RPKI client, no Terraform imports
internal/gen/                 generator; templates/*.json are the RIPE metadata templates
internal/provider/            provider, generic resource and data sources, tests
  objecttypes_gen.go          generated specs, do not edit
  overrides.go                hand-written spec overrides and descriptions
examples/, templates/, docs/  tfplugindocs input and output
```

## Design

All RIPE objects are an ordered list of `name: value` attributes. So one generic resource, `objectResource`, and one generic data source, `typedDataSource`, serve all types. An `ObjectSpec` with a list of `AttrSpec` configures them. The generator makes the specs from the templates. `applyOverrides` in `overrides.go` changes them. The Terraform type is `ripe_` plus the RIPE type, with `-` replaced by `_`. Attribute names also replace `-` with `_`.

The resource types are `aut-num`, `as-set`, `route`, `route6`, `route-set`, `filter-set`, `peering-set`, `rtr-set`, `inet-rtr`, `inetnum`, `inet6num`, `domain`, `person`, `role`, `mntner`, `organisation`, `irt` and `key-cert`. `as-block`, `poem` and `poetic-form` are out of scope. `ripe_roa` is hand-written. Each resource has a data source with the same attributes, except the write-only companions. `TestDataSourceMirrorsResource` enforces this. `data "ripe_object"` reads any type as a list of `{name, value, comment}`.

The schema has every template attribute. `TestSpecCoverage` fails on a missing or extra attribute. A template refresh (`make templates`) and `go generate` must be enough to cover a new RIPE attribute. MANDATORY becomes Required. OPTIONAL, CONDITIONAL and GENERATED become Optional. GENERATED attributes are also Computed. `created`, `last_modified` and the `key-cert` attributes `method`, `owner` and `fingerpr` are Computed only. SINGLE becomes a string. MULTIPLE becomes a list of strings, because RIPE keeps the order. Primary key attributes and `source` are RequiresReplace. Each resource also has `id`, the primary key as the API returns it. `source` defaults to the provider `default_source`.

The key attributes `person.nic-hdl`, `role.nic-hdl` and `organisation.organisation` are Optional and Computed. If the user does not set them, the provider sends `AUTO-1` and stores the key from the server. A configured `AUTO-n` stays in the state. An `AUTO-n` can have letters after the digits, for example `AUTO-1JS`. Update then sends the `id` in its place. `key-cert.key-cert` also accepts `AUTO-1` for an X.509 certificate, and RIPE makes the key `X509-<n>`. It stays Required and has no `AUTO-1` default, because a PGP key-cert needs a real `PGPKEY-<id>`. After an import, `AUTO-1` in the configuration plans a replace.

On create and update, the provider writes the planned values to the state. It takes only computed values from the response. On read, it rebuilds `value # comment`. It drops the comment `Filtered` on `source`, because RIPE adds it when it filters an object, and it is not part of the value. It normalises the API value and the state value (trim, collapse whitespace, lowercase). If they are equal, it keeps the state value. If not, it stores the API value, so real drift shows. Lists compare item by item in order. On read, a primary key attribute keeps its state value, because RIPE can rewrite a key (for example a prefix to a range) and Get uses the `id`. Import stores the API value for the key.

`mntner.auth` and `irt.auth` are Optional and Sensitive. Each has the write-only companions `auth_wo` (list) and `auth_wo_version` (number). A change of `auth_wo_version` plans an in-place update. A config validator needs at least one of `auth` and `auth_wo`. Create and update send `auth` lines first, then `auth_wo` lines from the configuration. Read keeps `auth` from the state and never compares it. Import sets `auth` to null and gives a warning.

The provider settings are `endpoint`, `default_source`, `api_key`, `passwords`, `rpki_endpoint` and `rpki_api_key`. The environment variables are `RIPE_ENDPOINT`, `RIPE_SOURCE`, `RIPE_API_KEY`, `RIPE_PASSWORDS`, `RIPE_RPKI_ENDPOINT` and `RIPE_RPKI_API_KEY`. The configuration wins over the environment, and the environment wins over the defaults. The setting is `default_source`, because Terraform reserves `source` in a `provider` block. `passwords` is deprecated, and a later minor version removes it. Do not use it in docs, examples or tests.

Credentials can be ephemeral values. Never copy a credential into state, private state, a diagnostic or a log. Only the clients hold credentials, in memory. Do not cache them between `Configure` calls. An unknown credential gives a client without it, and the API call that needs it fails with an error that names the setting. An unknown endpoint or source makes every call fail, so a call never reaches the wrong database. Plan and validate need no credentials, except a refresh of `ripe_roa`.

`ripe_roa` has no server ID. Its identity is `asn`, `prefix` and `max_length`, and its `id` is `AS64496:192.0.2.0/24:24`. IPv6 import IDs split at the first and the last colon. All user fields are RequiresReplace. `max_length` defaults to the prefix length. A validator requires the upper case `AS` form and a canonical prefix. Create fails when the ROA exists and tells the user to import it. A mutex in the client serialises publish calls.

## RIPE Database API behaviour

The production base URL is `https://rest.db.ripe.net`, source `RIPE`. The TEST base URL is `https://rest-test.db.ripe.net`, source `TEST`. Send and accept `application/json`. Get is `GET {base}/{source}/{type}/{key}?unfiltered`. Create is `POST {base}/{source}/{type}`. Update is `PUT {base}/{source}/{type}/{key}`. Delete is `DELETE {base}/{source}/{type}/{key}?reason=...`. The URL source and the body source must be the same. Path-escape the key. The API accepts `%2F` in `route` and `inet6num` keys.

The body is `{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[{"name":"aut-num","value":"AS64500"}]}}]}}`. A response object also has `type` and `primary-key.attribute[]`. An attribute can have `comment` and `link`. The ID is the `primary-key` values joined with no separator, for example `192.0.2.0/24AS64500` for a route. Errors are in `errormessages.errormessage[]` with `severity`, `text` and `args[].value`. The args fill the `%s` placeholders. The client returns the `Error` messages and drops `Warning` and `Info`. A 404 means not found. The client retries 429, 5xx and transport errors 3 times, from 500 ms with doubling.

PUT replaces the whole object. Create answers 409 when the object exists. A change can take up to 10 seconds to show in lookups. Only the sources `RIPE` and `TEST` accept writes. Each person or role object read counts against a daily limit of 1,000 for each IP address or account, and RIPE blocks all queries until midnight UTC after the limit. Each change sends e-mail to `notify` and `mnt-nfy`. The Release Candidate database is at `https://rest-rc.db.ripe.net` with source `RIPE`. RIPE changes values (https://docs.db.ripe.net/RIPE-Database-Structure/Character-Encoding, Appendix A). The REST API uses UTF-8, and RIPE converts values to NFC. It changes control characters other than tab, LF and CR, and code points that IDNA 2008 does not allow, to `?`. It changes a non-break space to a space and a soft hyphen to `-`. It converts an IDN in an e-mail attribute to Punycode. `address` and `reg-nr` accept only latin-1, and `org-name` only ASCII. RIPE converts an inetnum prefix to a range with spaces around the dash, an inet6num to canonical form, and the source to upper case. It removes a trailing dot from a reverse domain key, and an end-of-line comment from the first attribute and from `source`. It can replace a value that the user gives for a GENERATED attribute. An AUTO key can have letters after the digits, for example `AUTO-1JS`. RIPE removes leading zeros from an AS number and a trailing dot from `nserver`. RIPE sets `sponsoring-org`, most `inetnum`, `inet6num` and `aut-num` statuses, and all `org-type` values except `OTHER`. A new `organisation` needs an AUTO key. A deleted nic-hdl or organisation ID cannot be used again, and `person` and `role` share one nic-hdl namespace. The key of a key-cert is `PGPKEY-<id>`, or `X509-<n>`, which RIPE makes from `AUTO-1`. A deleted X.509 key cannot be used again. RIPE does not check that a `PGPKEY-<id>` auth line names an existing key-cert. RIPE checks `member-of` against `mbrs-by-ref` of the set on create and modify. The TEST database accepts a new `irt`, top-level `route-set`, `filter-set`, `peering-set` and `rtr-set` names with only `mnt-by`, and an `inet-rtr` whose `local-as` aut-num does not exist. Warnings, for example for `ds-rdata`, do not stop an update. Set names need the element `AS-`, `RS-`, `RTRS-`, `PRNG-` or `FLTR-`. An object that another object references cannot be deleted. RIPE keeps the attribute order. The server splits an end-of-line comment from the value into `comment`. It can change case and spacing.

Authenticate with an API key, sent as `Authorization: Basic <key>`. The key is the Base64 value that RIPE shows when it makes the key (https://docs.db.ripe.net/Appendices/Appendix-K--API-Keys). The maintainer needs an `auth: SSO <email>` line for the RIPE NCC Access account of the key. Release 1.121 (2026-03-04) removed password authentication for `mntner` and `irt`. The TEST database answers 401 "MD5 hashed password authentication is deprecated". The REST API accepts only API keys and client certificates. An `SSO` line authenticates updates only in the web UI, but it links an API key to the maintainer. The REST API does not accept PGP or X.509 signed updates. Client certificates use the host `rest-cert.db.ripe.net`, and the provider does not support them. An API key is valid for at most one year. A key can be limited to one maintainer. An authenticated GET with `unfiltered` returns the real `auth` lines of a maintainer that the key authorises.

Without a matching key, the API filters `auth` on read, and it adds the comment `Filtered` to `source` (`RIPE # Filtered`). An `SSO` line comes back as `SSO # Filtered`. A `PGPKEY-<id>` line comes back unfiltered.

Authorisation rules (https://docs.db.ripe.net/Authorisation/Authorisation-Model). Every new object needs at least one `mnt-by`, and one of these maintainers must authorise the create. A modify or delete needs a maintainer from `mnt-by` of the old object. On create only, RIPE also checks a parent, with its `mnt-lower`, or its `mnt-by` when it has no `mnt-lower`. For an `aut-num`, the parent is the as-block. For an `inetnum` or `inet6num`, it is the less specific object. For a hierarchical name such as `AS64496:AS-EXAMPLE`, it is the part before the last colon. For a `route` or `route6`, RIPE takes the first match of an exact route, a less specific route, an exact inetnum and a less specific inetnum. It uses `mnt-routes`, then `mnt-lower`, then `mnt-by` of that object. RIPE does not check the origin AS. The route authorisation pages say for route and route6 that the origin aut-num need not exist, but the origin must not be in reserved space. Only the route6 object page says that it must exist. A reference to an `organisation`, `mntner`, `irt`, `person` or `role` needs a maintainer from its `mnt-ref`, with no fallback to `mnt-by`. A `mnt-irt` reference also needs the `auth` of the irt. A new `as-set` must have a hierarchical name, and the parent aut-num must exist.

The metadata templates come from `GET https://rest.db.ripe.net/metadata/templates/{type}`. The shape is `templates.template[0].attributes.attribute[]` with `name`, `requirement`, `cardinality` and `keys`. The requirement values are MANDATORY, OPTIONAL, GENERATED and CONDITIONAL. The cardinality values are SINGLE and MULTIPLE. The keys values are PRIMARY_KEY, LOOKUP_KEY and INVERSE_KEY. The generator fails on another value. Every template has `created` and `last-modified` as GENERATED, and `source` as MANDATORY. `route` and `route6` have two primary key attributes, the prefix and `origin`.

The search API finds objects to import: `GET https://rest.db.ripe.net/search?inverse-attribute=mnt-by&query-string=<MNTNER>&type-filter=<type>&source=<source>&flags=no-referenced&flags=no-irt&limit=<n>&offset=<n>`. Without `no-referenced`, the answer also has referenced objects, and `limit` counts them. No result gives 404 with an `errormessages` body.

The TEST database (https://docs.db.ripe.net, Appendix J) is reset every day at midnight UTC. It needs an API key of the type `Maintainer` from https://apps-test.db.ripe.net/db-web-ui/api-keys, with no maintainer limit. A key from the production web UI gives 401 there. A key from the LIR Portal does not work for the database. A new maintainer with itself in `mnt-by` and an `SSO` line for the key account authorises itself, also when the line is only in `auth_wo`. The root AS block and the large address blocks have the maintainer `TEST-DBM-MNT`. `JS1-TEST` exists. In the web UI, a user can select any maintainer, also `TEST-DBM-MNT`, and the web UI adds the user's RIPE NCC Access account to it as an `SSO` line. After that, the API key authorises as that maintainer. The REST API cannot do this step. The nightly reset removes the line, so repeat the step on each day of a level 2 or level 3 test run. A route test cannot make its own parent inetnum, because an allocation needs an organisation with `org-type: LIR`.

## RPKI API behaviour

The docs are at https://www.ripe.net/publications/documentation/developer-documentation/rpki-management-api/. They link no OpenAPI file. The production base is `https://my.ripe.net/api/rpki`, and the pilot is `https://localcert.ripe.net/api/rpki`. Every call needs the key from the LIR Portal in the header `ncc-api-authorization`, also a GET. Do not use the deprecated `?key=` parameter. The API is not available for sponsored (PI or Legacy) resources.

`GET {base}/roas` answers a JSON array. Each item has `asn` (for example `AS12654`), `prefix`, `maximalLength` and the read-only counters `_numberOfValidsCaused` and `_numberOfInvalidsCaused`. `POST {base}/roas/publish` takes `{"added": [...], "deleted": [...]}` with `asn`, `prefix` and `maximalLength`. The docs show `maximalLength` as a number and as a string, so the client reads both and sends a string. If the pilot rejects a string, change `publishROA` in `internal/rpki/client.go`. A wrong key gives 401 with an empty body. A prefix that you do not hold gives 403 with `{"error": "..."}`. Bad JSON or an unknown prefix gives 400. The docs do not describe the publish answer, atomicity, rate limits or a duplicate ROA.

## Acceptance tests

The tests are in `internal/provider/*_acc_test.go`. `accPreCheck` fails unless `RIPE_ENDPOINT` is `https://rest-test.db.ripe.net` and `RIPE_SOURCE` is `TEST`. Each test makes its own maintainer `TFACC-<random>-MNT` and a random private AS number from 4200000000 to 4294967294. The user sets these variables:

```
export RIPE_ENDPOINT=https://rest-test.db.ripe.net
export RIPE_SOURCE=TEST
export RIPE_API_KEY='<Base64 key>'
export RIPE_TEST_AUTH='SSO <email of the key account>'
export RIPE_TEST_CONTACT=JS1-TEST
```

Then `make testacc` runs the tests. The maintainer, filtered auth, person, write-only and ephemeral credentials tests passed on 2026-12-10. The `as-set` and `aut-num` tests skip unless `RIPE_TEST_RESOURCE_AUTH=1`, which means the key authorises the parent AS block. The route tests skip unless `RIPE_TEST_PREFIX4` or `RIPE_TEST_PREFIX6` is a prefix that the key authorises. `TestAccRoa` needs `RIPE_RPKI_ENDPOINT`, `RIPE_RPKI_API_KEY` and `RIPE_TEST_ROA_PREFIX`. These tests did not run. So it is not known if `ImportStateVerify` finds attributes that RIPE rewrites in these types. If it does, add them to `ImportStateVerifyIgnore` with a one-line reason. It is also not known if RIPE accepts an `as-set` member AS that does not exist.

## Open questions for the user

Who owns the GPG key and the registry account for `willhaben`? The release needs the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`, the public key in the registry, and the repository variable `RELEASES_ENABLED=true`. Until then, a tag push publishes nothing. The tags `v0.1.0` and `v0.1.1` exist only in the user's local clone. Their `release.yml` has no guard, so do not push them before releases work. Do not delete or move them.
