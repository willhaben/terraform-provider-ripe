---
name: acceptance-tests
description: How the TF_ACC acceptance tests run against the RIPE TEST database, the credential levels and the TEST database facts. Read before you write or change a *_acc_test.go file.
---

# Acceptance tests

The tests are in `internal/provider/*_acc_test.go`. `accPreCheck` fails unless `RIPE_ENDPOINT` is `https://rest-test.db.ripe.net` and `RIPE_SOURCE` is `TEST`. Each test makes its own maintainer `TFACC-<random>-MNT` and a random private AS number from 4200000000 to 4294967294. The user runs `make testacc` with these variables:

```
export RIPE_ENDPOINT=https://rest-test.db.ripe.net
export RIPE_SOURCE=TEST
export RIPE_API_KEY='<Base64 key>'
export RIPE_TEST_AUTH='SSO <email of the key account>'
export RIPE_TEST_CONTACT=JS1-TEST
```

## Credential levels

Level 1 needs only the key and the maintainer that the test makes. Level 2 also needs a prefix that the key authorises (`RIPE_TEST_PREFIX4`, `RIPE_TEST_PREFIX6`), for the route tests. Level 3 also needs the AS block (`RIPE_TEST_RESOURCE_AUTH=1`), for the `as-set` and `aut-num` tests. Level 4 is a rule that only RIPE NCC can meet. No test can reach it. `TestAccRoa` needs `RIPE_RPKI_ENDPOINT`, `RIPE_RPKI_API_KEY` and `RIPE_TEST_ROA_PREFIX`. A test skips when its variables are not set.

On 2026-12-10, all level 1 tests passed: maintainer, filtered auth, data source auth, person, write-only, ephemeral credentials, key-cert X.509, irt, the four set types and inet-rtr with `member-of`. The level 2 and 3 tests and `TestAccRoa` did not run. So it is not known if `ImportStateVerify` finds attributes that RIPE rewrites in these types. If it does, add them to `ImportStateVerifyIgnore` with a one-line reason. It is also not known if RIPE accepts an `as-set` member AS that does not exist.

## TEST database

The TEST database (Appendix J) is reset every day at midnight UTC. It needs an API key of the type `Maintainer` from https://apps-test.db.ripe.net/db-web-ui/api-keys, with no maintainer limit. A key from the production web UI gives 401. A key from the LIR Portal does not work for the database. `JS1-TEST` exists.

A new maintainer with itself in `mnt-by` and an `SSO` line for the key account authorises itself, also when the line is only in `auth_wo`. The root AS block and the large address blocks have the maintainer `TEST-DBM-MNT`. In the web UI, a user can select any maintainer, also `TEST-DBM-MNT`, and the web UI adds the user's RIPE NCC Access account to it as an `SSO` line. After that, the API key authorises as that maintainer. The REST API cannot do this step. The nightly reset removes the line, so repeat the step on each day of a level 2 or 3 run. A route test cannot make its own parent inetnum, because an allocation needs an organisation with `org-type: LIR`.
