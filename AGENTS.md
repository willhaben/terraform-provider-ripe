# terraform-provider-ripe

A Terraform provider for the RIPE Database REST API and the RIPE NCC RPKI Management API. It uses the Terraform Plugin Framework. The module is `github.com/willhaben/terraform-provider-ripe`. The registry address is `registry.terraform.io/willhaben/ripe`. The license is MPL-2.0. The provider needs Terraform 1.11 or later, for write-only attributes.

Read the skill for your task before you change code:

| Task | Read |
|---|---|
| `internal/ripe`, mapping, overrides, `fakeRIPE`, RIPE docs text | `.agents/skills/ripe-api/SKILL.md` |
| `internal/rpki`, `ripe_roa`, `fakeRPKI` | `.agents/skills/rpki-api/SKILL.md` |
| `*_acc_test.go` | `.agents/skills/acceptance-tests/SKILL.md` |

## Rules for agents

If a change needs a different decision in this file, stop and report it. `AGENTS.md` is the only instruction file. Do not add files for one agent tool, such as `CLAUDE.md`. Put skills in `.agents/skills/<name>/SKILL.md`.

Write all text in ASD-STE100 Simplified Technical English: docs, schema descriptions, errors, comments, commit messages and these files. Use short sentences, active voice and the same word for the same thing. In docs and descriptions, write prose, not bullet lists. Say ingress and egress traffic, allowed and blocked, allowlist and blocklist.

Comments are single-line and explain why, not what. Always describe what a regex matches. A comment describes the code as it is now. History goes in the commit message. Do not keep commented-out code.

Write modern Go for the version in `go.mod`. If your tool has the JetBrains Modern Go Guidelines (`use-modern-go`), check each Go file with it before you edit it, and each changed Go file again as the last step before the commit. Use `encoding/json/v2` (and `encoding/json/jsontext` where needed) for all JSON code. Do not import `encoding/json`. Use the latest HashiCorp libraries. Do not hand-write per-type code that the generator can make.

Before each commit, run `go generate ./... && go build ./... && go vet ./... && go test ./...`, then `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run` and `make docs`. After that, `git status` must be clean, because CI fails on generated changes. Do not run acceptance tests (`TF_ACC=1`). The user runs them.

Test with the fake servers `fakeRIPE` (`internal/provider/fake_ripe_test.go`) and `fakeRPKI` (`fake_rpki_test.go`), and extend them when a test needs more API behaviour. The fields `ripeConfig` and `rpkiConfig` of `ripeProvider` point the provider at them. Lifecycle tests need a `terraform` binary.

Never send a write request to the production RIPE Database (`rest.db.ripe.net`) or the production RPKI API. Read-only GETs are allowed.

Make a branch from `main` for each change. Do not push, because pushes need the user's hardware key. Use Conventional Commits, for example `feat: add ripe_aut_num`. A PR description has a `# Why` section of up to 60 words, with no per-file detail. Add a `# How` section only for context that the diff does not show, at most two paragraphs of up to 60 words, with the test evidence.

The project uses Semantic Versioning with major version 0. A feature or object type increases the minor version. A fix increases the patch version. Docs, tests, CI and these files do not change the version. Add user-visible changes under `## [Unreleased]` in `CHANGELOG.md` (Keep a Changelog: `Added`, `Changed`, `Fixed`, `Removed`). Do not choose a version or make tags. The reviewer makes the commit `chore: release X.Y.Z` and the annotated tag `vX.Y.Z`, and pushes only `main` and that tag, never `--tags`.

## Layout

```
internal/ripe/                RIPE Database client, no Terraform imports
internal/rpki/                RPKI client, no Terraform imports
internal/gen/                 generator; templates/*.json are the RIPE metadata templates
internal/provider/            provider, generic resource and data sources, tests
  objecttypes_gen.go          generated specs, do not edit
  overrides.go                spec overrides, descriptions and notes
  rules.go                    plan-time RIPE rules
examples/, templates/, docs/  tfplugindocs input and output
```

## Design

One generic resource, `objectResource`, and one generic data source, `typedDataSource`, serve all RIPE types, because every object is an ordered list of `name: value` attributes. The generator makes an `ObjectSpec` with `AttrSpec`s from each template, and `applyOverrides` in `overrides.go` changes them. The Terraform type is `ripe_` plus the RIPE type. Type and attribute names use `_` in place of `-`. The types are `aut-num`, `as-set`, `route`, `route6`, `route-set`, `filter-set`, `peering-set`, `rtr-set`, `inet-rtr`, `inetnum`, `inet6num`, `domain`, `person`, `role`, `mntner`, `organisation`, `irt` and `key-cert`. `as-block`, `poem` and `poetic-form` are out of scope. `ripe_roa` is hand-written. Each data source has the resource attributes except the write-only ones (`TestDataSourceMirrorsResource`). `data "ripe_object"` reads any type as a list of `{name, value, comment}`.

The schema has every template attribute (`TestSpecCoverage`), so `make templates` and `go generate` cover a new RIPE attribute. MANDATORY is Required. OPTIONAL, CONDITIONAL and GENERATED are Optional, and GENERATED is also Computed. SINGLE is a string. MULTIPLE is a list, because RIPE keeps the order. `id` is the primary key as the API returns it. `source` defaults to `default_source`.

These attributes are Computed only: `created`, `last_modified`, the key-cert `method`, `owner` and `fingerpr`, and the `serverSet` override list, which has `sponsoring-org` of aut-num, inetnum and inet6num, and aut-num `status`. RIPE rejects the removal of `sponsoring-org` in a PUT, so an update sends the state value of a `serverSet` attribute back, and a create does not send it.

These attributes are RequiresReplace: the primary keys, `source`, and the `replaceOnChange` list, which has inet6num `status` and `assignment-size`. RIPE does not allow a change of them. The replace check compares normalised values. `ObjectSpec.Rules` checks stable RIPE rules at plan time. A rule needs no database data and skips unknown and null values. Add a rule in `overrides.go` and test it in `rules_test.go`.

`person.nic-hdl`, `role.nic-hdl` and `organisation.organisation` are Optional and Computed. Without a value, create sends `AUTO-1` and stores the server key. A configured `AUTO-n` (also `AUTO-1JS`) stays in the state, and update sends the `id` in its place. `key-cert.key-cert` accepts `AUTO-1` for X.509 but stays Required, because a PGP key-cert needs `PGPKEY-<id>`. After an import, `AUTO-1` in the configuration plans a replace.

Create and update write the planned values to the state and take only computed values from the answer. Read rebuilds `value # comment` and drops the `Filtered` comment on `source`. It normalises both sides with the RIPE rewrites (NFC, soft hyphen, non-break space, `nserver` dot), trim, whitespace collapse and lowercase. `caseSensitiveAttrs` keep their case. If the values are equal, read keeps the state value. If not, it stores the API value, so drift shows. Lists compare item by item. A primary key keeps its state value, because RIPE rewrites keys and Get uses the `id`. Import stores the API key value.

`mntner.auth` and `irt.auth` are Optional and Sensitive, with write-only companions `auth_wo` and `auth_wo_version`. A change of `auth_wo_version` plans an in-place update. A validator needs `auth` or `auth_wo`. Requests send `auth`, then `auth_wo`. Read keeps `auth` from the state and never compares it. Import sets it to null with a warning.

Provider settings are `endpoint`, `default_source`, `api_key`, `passwords`, `rpki_endpoint` and `rpki_api_key`, with the environment variables `RIPE_ENDPOINT`, `RIPE_SOURCE`, `RIPE_API_KEY`, `RIPE_PASSWORDS`, `RIPE_RPKI_ENDPOINT` and `RIPE_RPKI_API_KEY`. The configuration wins over the environment. The environment wins over the defaults. Terraform reserves `source` in a provider block, so the setting is `default_source`. `passwords` is deprecated; do not use it in docs, examples or tests.

Credentials can be ephemeral. Never copy a credential into state, private state, a diagnostic or a log. Only the clients hold them, in memory. Do not cache them between `Configure` calls. An unknown credential gives a client without it, and a call that needs it fails with an error that names the setting. An unknown endpoint or source makes every call fail. Plan and validate need no credentials, except a refresh of `ripe_roa`.

`ripe_roa` has no server ID. Its `id` is `asn:prefix:max_length`, for example `AS64496:192.0.2.0/24:24`. IPv6 import IDs split at the first and the last colon. All user fields are RequiresReplace. `max_length` defaults to the prefix length. A validator requires upper case `AS` and a canonical prefix. Create fails when the ROA exists and tells the user to import it. A client mutex serialises publish calls.

## Open questions for the user

Who owns the GPG key and the registry account for `willhaben`? A release needs the secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`, the public key in the registry, and the variable `RELEASES_ENABLED=true`. Until then, a tag push publishes nothing. The tags `v0.1.0` and `v0.1.1` exist only in the user's local clone, and their `release.yml` has no guard. Do not push, delete or move them.
