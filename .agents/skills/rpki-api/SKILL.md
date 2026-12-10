---
name: rpki-api
description: RIPE NCC RPKI Management API behaviour for ripe_roa. Read before you change internal/rpki, ripe_roa or fakeRPKI.
---

# RPKI API behaviour

The docs are at https://www.ripe.net/publications/documentation/developer-documentation/rpki-management-api/. They link no OpenAPI file. Production is `https://my.ripe.net/api/rpki`, and the pilot is `https://localcert.ripe.net/api/rpki`. Every call, also a GET, needs the LIR Portal key in the header `ncc-api-authorization`. Do not use the deprecated `?key=` parameter. The API is not available for sponsored (PI or Legacy) resources.

`GET {base}/roas` answers a JSON array. Each item has `asn` (for example `AS12654`), `prefix`, `maximalLength` and the read-only counters `_numberOfValidsCaused` and `_numberOfInvalidsCaused`. `POST {base}/roas/publish` takes `{"added": [...], "deleted": [...]}` with `asn`, `prefix` and `maximalLength`. The docs show `maximalLength` as a number and as a string, so the client reads both and sends a string. If the pilot rejects a string, change `publishROA` in `internal/rpki/client.go`.

A wrong key gives 401 with an empty body. A prefix that you do not hold gives 403 with `{"error": "..."}`. Bad JSON or an unknown prefix gives 400. The docs do not describe the publish answer, atomicity, rate limits or a duplicate ROA.
