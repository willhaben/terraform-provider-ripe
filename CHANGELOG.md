# Changelog

All notable changes to this provider are in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). The project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The major version stays 0 until the first stable release. A new feature or a new RIPE object type increases the minor version. A fix increases the patch version.

## [Unreleased]

### Added

- The resources and the data sources show the warnings of the RIPE Database as Terraform warnings, also when the call succeeds. Examples are a warning about an API key that expires soon, and a warning about a `ds-rdata` value.
- The plan checks stable RIPE rules before the apply. `country` and `language` need two letters. A `ripe_filter_set` needs exactly one of `filter` and `mp_filter`, and a `ripe_peering_set` exactly one of `peering` and `mp_peering`. The `holes` and `pingable` values of a route must be inside the route prefix. A `ripe_role` must not name its own handle in `admin_c` or `tech_c`. `as_name` must be a valid name and not an RPSL reserved word. Set names need their type element, for example `AS-`. No value can be an empty string, except the lines of `certif`.

### Changed

- A change of `status` or `assignment_size` of a `ripe_inet6num` now plans a replace. Before, the plan showed an update that RIPE rejects at apply. RIPE blocks the delete when more specific objects or other references exist, so use `prevent_destroy` to stop an unplanned replace.
- Breaking change: `sponsoring_org` of `ripe_aut_num`, `ripe_inetnum` and `ripe_inet6num`, and `status` of `ripe_aut_num`, are now computed only. Only RIPE NCC sets these values. A configuration that sets them now fails at plan time, so remove them. An update sends the current value back to RIPE unchanged, because RIPE rejects an update that removes `sponsoring-org`.

### Fixed

- The plan now rejects a comma in one item of a list attribute that RIPE splits, for example `mnt_by = ["A-MNT, B-MNT"]`. RIPE stores such an item as two lines, so the state differed from RIPE and each plan showed drift. The attributes are `mnt_by`, `mnt_lower`, `mnt_routes`, `mnt_domains`, `mnt_ref`, `mnt_irt`, `admin_c`, `tech_c`, `zone_c`, `member_of`, `mbrs_by_ref`, `members` and `mp_members`. Put each value in its own item. Free text such as `remarks` keeps its commas.
- An import with a key in the wrong case, for example `as64500`, now stores the `id` as RIPE returns it (`AS64500`). RIPE keys have no case.
- An error message of RIPE that is about one attribute now starts with the attribute name, for example `remarks: <text>`. Before, the name was lost. The provider never shows the attribute value, because it can hold a secret.
- A refresh right after a create no longer removes the new resource from the state. RIPE can need up to 10 seconds to show a new object in a lookup. A 404 in the first 15 seconds after a create now makes the provider look again once per second before it treats the object as gone.
- A create no longer retries after a connection error or a 5xx answer. RIPE can finish the create anyway, and the retry failed with 409 and left an object that is not in the state. The error now says that the object may exist and that you can import it.
- The refresh no longer shows drift for values that RIPE converts: NFC form, a soft hyphen, a non-break space, and the trailing dot of an `nserver` host.
- The drift check now keeps the case of free-text attributes such as `descr`, `remarks`, `address`, `org_name`, `person`, `role` and `certif`. Before, a change of case in them did not show as drift.
- A key that RIPE rewrites no longer plans a replace. This covers an `inetnum` prefix that becomes a range, an `inet6num` in canonical form, a reverse `domain` with a trailing dot, an end-of-line comment on the first attribute, and an AS number with leading zeros. An import now stores the key as the API returns it.
- A `ripe_mntner` or `ripe_irt` no longer plans a replace when the API key does not match the maintainer. RIPE then adds the comment `Filtered` to `source`, and the provider now ignores it. The data source `ripe_object` also drops this comment.
- A `ripe_key_cert` with `key_cert = "AUTO-1"` no longer plans a replace after the first refresh. The key `X509-<n>` from the server stays in `id`, and the configured value stays in the state.
- An AUTO key with letters after the digits, for example `AUTO-1JS`, is now accepted for `nic_hdl` and `organisation`, and does not plan a replace.

## [0.6.1] - 2026-12-10

### Changed

- The provider setting `passwords` and the environment variable `RIPE_PASSWORDS` are deprecated. Since release 1.121, the RIPE Database does not accept maintainer passwords. Terraform shows a warning when you set `passwords`. Use `api_key`. A later version removes the setting.

### Fixed

- The docs and examples no longer use `MD5-PW` lines and maintainer passwords, because the RIPE Database rejects them. They use an API key and `SSO` lines.

## [0.6.0] - 2026-12-10

### Added

- A data source for each resource, with the same name and the same attributes, for example `data "ripe_aut_num"` and `data "ripe_roa"`. The primary key attributes are the inputs, and all other attributes are computed. The data source `ripe_object` stays for object types without a resource.
- A guide that explains how to bring existing RIPE Database objects and ROAs under Terraform control with `import` blocks. It has the import ID of each resource, a script that lists the objects of a maintainer, and a section about tests for your own modules.

## [0.5.0] - 2026-12-10

### Added

- A description for each resource, an example and an import example for each resource, and a provider documentation page. The page explains authentication, the TEST database, ephemeral credentials, write-only attributes and sources.
- Resource `ripe_roa` for Route Origin Authorisations in the RIPE NCC RPKI service. A change of any attribute replaces the ROA.
- Provider settings `rpki_endpoint` and `rpki_api_key`, with the environment variables `RIPE_RPKI_ENDPOINT` and `RIPE_RPKI_API_KEY`. The provider accepts an ephemeral or unknown `rpki_api_key`.

## [0.4.0] - 2026-12-10

### Added

- Data source `ripe_object`. It reads one object of any type from the RIPE Database and returns its attributes in the order of the API, each with name, value and comment.

## [0.3.0] - 2026-12-10

### Added

- Provider settings `endpoint`, `default_source`, `api_key` and `passwords`. Each setting has an environment variable as a fallback: `RIPE_ENDPOINT`, `RIPE_SOURCE`, `RIPE_API_KEY` and `RIPE_PASSWORDS`. The provider accepts ephemeral and unknown values for `api_key` and `passwords`.

### Changed

- The provider rejects an endpoint that is not an https URL.
- A write call without an API key or a password fails with an error that names the settings. Plan and read calls need no credentials.

### Fixed

- A resource now uses its own `source` in the request URL, so the URL and the request body always name the same source.

## [0.2.0] - 2026-12-09

### Added

- Resources for 18 RIPE Database object types: `ripe_aut_num`, `ripe_as_set`, `ripe_route`, `ripe_route6`, `ripe_route_set`, `ripe_filter_set`, `ripe_peering_set`, `ripe_rtr_set`, `ripe_inet_rtr`, `ripe_inetnum`, `ripe_inet6num`, `ripe_domain`, `ripe_person`, `ripe_role`, `ripe_mntner`, `ripe_organisation`, `ripe_irt` and `ripe_key_cert`. Each resource has every attribute of the RIPE object template, and supports create, read, update, delete and import.
- Write-only attribute `auth_wo` and its trigger `auth_wo_version` for `ripe_mntner` and `ripe_irt`. Secret `auth` lines do not go into the state.

## [0.1.1] - 2026-12-09

### Fixed

- The code passes golangci-lint.

## [0.1.0] - 2026-12-09

### Added

- Provider skeleton on the Terraform Plugin Framework, with the registry address `registry.terraform.io/willhaben/ripe`.
- HTTP client for the RIPE Database REST API, with API key and password authentication, retries and redaction of credentials in errors.
- Generator that makes the object type specs from the RIPE metadata templates.
- GitHub Actions workflows for tests and releases, and Dependabot.

[Unreleased]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.6.1...HEAD
[0.6.1]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/willhaben/terraform-provider-ripe/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/willhaben/terraform-provider-ripe/releases/tag/v0.1.0
