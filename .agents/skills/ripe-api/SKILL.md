---
name: ripe-api
description: RIPE Database REST API behaviour, value rewrites, authentication and authorisation rules. Read before you change internal/ripe, mapping, overrides, fakeRIPE or RIPE docs text.
---

# RIPE Database API behaviour

## Requests

Production is `https://rest.db.ripe.net` with source `RIPE`. TEST is `https://rest-test.db.ripe.net` with source `TEST`. The Release Candidate database is `https://rest-rc.db.ripe.net` with source `RIPE`. Send and accept `application/json`.

| Call | Request |
|---|---|
| Get | `GET {base}/{source}/{type}/{key}?unfiltered` |
| Create | `POST {base}/{source}/{type}` |
| Update | `PUT {base}/{source}/{type}/{key}` (replaces the whole object) |
| Delete | `DELETE {base}/{source}/{type}/{key}?reason=...` |

The URL source and the body source must be the same. Path-escape the key. `%2F` works in `route` and `inet6num` keys. The body is `{"objects":{"object":[{"source":{"id":"TEST"},"attributes":{"attribute":[{"name":"aut-num","value":"AS64500"}]}}]}}`. A response object also has `type` and `primary-key.attribute[]`. An attribute can have `comment` and `link`. The ID is the `primary-key` values joined with no separator, for example `192.0.2.0/24AS64500`.

## Answers and errors

Messages are in `errormessages.errormessage[]` with `severity`, `text` and `args[].value`. The args fill the `%s` placeholders. The client returns `Error` messages as the error. It returns `Warning` messages with the object, also on success. The provider shows them as Terraform warnings. It drops `Info`. It removes credentials from all texts. A 404 means not found. Create answers 409 when the object exists. A change can take up to 10 seconds to show in lookups.

The client retries 429, 5xx and transport errors 3 times, from 500 ms with doubling. A POST retries only 429, because RIPE can finish a create after a broken connection or a 5xx. That error tells the user that the object may exist and to import it.

## Sources and limits

Only `RIPE` and `TEST` accept new objects. GRS sources are read-only. `RIPE-NONAUTH` exists in production (read-only GET, 2026-12-10). The RIPE docs have no page on it, and its write behaviour is not tested. Each person or role object read counts against a daily limit of 1,000 for each IP address or account. After the limit, RIPE blocks all queries until midnight UTC. Each change sends e-mail to `notify` and `mnt-nfy`.

## Value rewrites

See https://docs.db.ripe.net/RIPE-Database-Structure/Character-Encoding and Appendix A. RIPE keeps the attribute order. It splits a comma list in one value of a list attribute such as `mnt-by` into one line for each item, but it keeps the commas of free text such as `remarks` (tested in TEST). It splits an end-of-line comment into `comment`. It can change case and spacing. It converts to NFC. It changes control characters other than tab, LF and CR, and code points that IDNA 2008 does not allow, to `?`. It changes a non-break space to a space and a soft hyphen to `-`. It converts an IDN in an e-mail attribute to Punycode. `address` and `reg-nr` accept only latin-1, and `org-name` only ASCII.

For keys, RIPE converts an inetnum prefix to a range with spaces around the dash, and an inet6num to canonical form. It removes a trailing dot from a reverse domain key and from `nserver`, and leading zeros from an AS number. It removes an end-of-line comment from the first attribute and from `source`, and it writes the source in upper case. It can replace a value that the user gives for a GENERATED attribute.

## Object rules

RIPE NCC sets `sponsoring-org`, most `inetnum`, `inet6num` and `aut-num` statuses, and all `org-type` values except `OTHER`. RIPE rejects a change of `status` or `assignment-size` of an `inet6num`. A new `organisation` needs an AUTO key. An AUTO key can have letters after the digits, for example `AUTO-1JS`. A deleted nic-hdl or organisation ID cannot be used again. `person` and `role` share one nic-hdl namespace. A key-cert key is `PGPKEY-<id>`, or `X509-<n>` that RIPE makes from `AUTO-1`. A deleted X.509 key cannot be used again. RIPE checks that a `PGPKEY-<id>` auth line names an existing key-cert. A create of a mntner with an unknown `PGPKEY-<id>` fails with 400 `auth: Unknown object referenced` (tested in TEST). RIPE accepts a PGP key-cert whose `PGPKEY-<id>` does not match the key (tested in TEST).

Set names need the element `AS-`, `RS-`, `RTRS-`, `PRNG-` or `FLTR-`. A filter-set needs exactly one of `filter` and `mp-filter`, and a peering-set needs exactly one of `peering` and `mp-peering` (tested in TEST, 2026-12-10). RIPE checks `member-of` against `mbrs-by-ref` of the set on create and modify. An object that another object references cannot be deleted. Warnings, for example for `ds-rdata`, do not stop an update.

TEST accepts a new `irt`, top-level `route-set`, `filter-set`, `peering-set` and `rtr-set` names with only `mnt-by`, and an `inet-rtr` whose `local-as` aut-num does not exist.

## Authentication

Send the API key as `Authorization: Basic <key>`. The key is the Base64 value that RIPE shows when it makes the key (Appendix K). The maintainer needs an `auth: SSO <email>` line for the RIPE NCC Access account of the key. Release 1.121 (2026-03-04) removed password authentication, and TEST answers 401 "MD5 hashed password authentication is deprecated". The REST API accepts only API keys and client certificates. It does not accept PGP or X.509 signed updates. Client certificates use `rest-cert.db.ripe.net`, and the provider does not support them. An `SSO` line authenticates updates only in the web UI, but it links an API key to the maintainer. A key is valid for at most one year. A key can be limited to one maintainer.

An authenticated GET with `unfiltered` returns the real `auth` lines of a maintainer that the key authorises. Without a matching key, RIPE filters `auth` (`SSO # Filtered`) and adds the comment `Filtered` to `source` (`RIPE # Filtered`). A `PGPKEY-<id>` line comes back unfiltered.

## Authorisation

See https://docs.db.ripe.net/Authorisation/Authorisation-Model. A new object needs at least one `mnt-by`, and one of these maintainers must authorise the create. A modify or delete needs a maintainer from `mnt-by` of the old object. On create only, RIPE also checks the parent with its `mnt-lower`, or with its `mnt-by` when it has no `mnt-lower`. The parent of an `aut-num` is the as-block. The parent of an `inetnum` or `inet6num` is the less specific object. The parent of a hierarchical name such as `AS64496:AS-EXAMPLE` is the part before the last colon. A new `as-set` must have a hierarchical name, and the parent aut-num must exist.

For a `route` or `route6`, RIPE takes the first match of an exact route, a less specific route, an exact inetnum and a less specific inetnum. It uses `mnt-routes`, then `mnt-lower`, then `mnt-by` of that object. RIPE does not check the origin AS. The route authorisation pages say that the origin aut-num does not have to exist. The origin must not be in reserved space. Only the route6 object page says that it must exist.

A reference to an `organisation`, `mntner`, `irt`, `person` or `role` needs a maintainer from its `mnt-ref`, with no fallback to `mnt-by`. A `mnt-irt` reference also needs the `auth` of the irt. RIPE checks `mnt-ref` only for a new reference. A modify that keeps an existing `org` reference works after the organisation removes the maintainer from `mnt-ref` (tested in TEST, 2026-12-10).

## Templates and search

Templates come from `GET https://rest.db.ripe.net/metadata/templates/{type}`. The shape is `templates.template[0].attributes.attribute[]`. Each attribute has `name`, `requirement`, `cardinality` and `keys`. The requirement values are MANDATORY, OPTIONAL, GENERATED and CONDITIONAL. The cardinality values are SINGLE and MULTIPLE. The keys values are PRIMARY_KEY, LOOKUP_KEY and INVERSE_KEY. The generator fails on another value. Every template has `created` and `last-modified` as GENERATED and `source` as MANDATORY. `route` and `route6` have two primary key attributes, the prefix and `origin`.

The search API finds objects to import: `GET https://rest.db.ripe.net/search?inverse-attribute=mnt-by&query-string=<MNTNER>&type-filter=<type>&source=<source>&flags=no-referenced&flags=no-irt&limit=<n>&offset=<n>`. Without `no-referenced`, the answer has referenced objects too, and `limit` counts them. No result gives 404 with an `errormessages` body. A 200 answer can also have `errormessages`.
