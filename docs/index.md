---
page_title: "ripe Provider"
subcategory: ""
description: |-
    Manages objects in the RIPE Database. All settings are optional. Plan and validate need no credentials. Each credential can be an ephemeral value.
---

# ripe Provider

Manages objects in the RIPE Database. All settings are optional. Plan and validate need no credentials. Each credential can be an ephemeral value.

The provider has one resource and one data source for each object type that users can change in the RIPE Database. Each resource has every attribute of the RIPE object template. The data source `ripe_object` reads an object of any type. The resource `ripe_roa` manages RPKI ROAs. The provider uses the RIPE REST API. It needs Terraform 1.11 or later.

## Example usage

```terraform
variable "ripe_api_key" {
  type      = string
  sensitive = true
}

variable "ripe_rpki_api_key" {
  type      = string
  sensitive = true
}

# Every setting is optional. Each one has an environment variable as a fallback.
provider "ripe" {
  # Use the TEST database while you try the provider.
  endpoint       = "https://rest-test.db.ripe.net"
  default_source = "TEST"

  # Write calls need an API key. The maintainer of each object must have an SSO auth line for the account of the key.
  api_key = var.ripe_api_key

  # Only ripe_roa uses these settings. Use the RPKI pilot while you try the provider.
  rpki_endpoint = "https://localcert.ripe.net/api/rpki"
  rpki_api_key  = var.ripe_rpki_api_key
}
```

## Authentication

Use an API key. Plan, validate and read calls of public objects need no credentials. A create, update or delete call fails with an error that names the setting when you set no API key.

Set `api_key` or the environment variable `RIPE_API_KEY`. The value is the Base64 string that RIPE shows when you make the key. The provider sends it with HTTP Basic authentication. The maintainer of each object must have an `auth` line `SSO <email>` for the RIPE NCC Access account of the key. An API key is valid for at most one year. You can limit a key to one maintainer. Make a new key before the old key expires.

The setting `passwords` and the environment variable `RIPE_PASSWORDS` are deprecated. Since release 1.121, the RIPE Database does not accept maintainer passwords. A later version of the provider removes the setting.

A value in the configuration wins over the environment variable. The environment variable wins over the default.

## TEST database

Use the RIPE TEST database to try the provider. Set `endpoint` to `https://rest-test.db.ripe.net` and `default_source` to `TEST`. You can also set the environment variables `RIPE_ENDPOINT` and `RIPE_SOURCE`. The TEST database has its own maintainers. Write calls to the production database change real data.

## Ephemeral credentials

You can pass `api_key` and `rpki_api_key` as ephemeral values. This needs Terraform 1.10 or later. Terraform does not write ephemeral values to the plan or the state. The provider reads the values again in each phase and keeps none of them.

```terraform
ephemeral "vault_kv_secret_v2" "ripe" {
  mount = "secret"
  name  = "ripe"
}

provider "ripe" {
  api_key = ephemeral.vault_kv_secret_v2.ripe.data["api_key"]
}
```

An unknown credential does not cause an error at plan time. A call that needs the credential fails with an error that names the setting.

## Write-only attributes

The `auth` attribute of `ripe_mntner` and `ripe_irt` can hold lines that you do not want in the state, for example `SSO <email>` with a personal e-mail address. Put these lines in `auth_wo`, a write-only attribute. Terraform sends it to the provider during apply and never stores it. Write-only attributes need Terraform 1.11 or later. Older versions fail only when you set a write-only attribute.

Terraform cannot see a change in a write-only value. Change the number in `auth_wo_version` to update the object after you change `auth_wo`. Use `auth` for lines that are not secret, for example `SSO noc@example.net` or `PGPKEY-<id>`. Set at least one of `auth` and `auth_wo`. The provider keeps `auth` from the state and never compares it with the answer of the API.

## Sources

Each object belongs to a source, for example `RIPE` or `TEST`. The setting `default_source` is the source for all resources that do not set their own `source`. A resource can set `source` to use another source. Only the sources `RIPE` and `TEST` accept new objects. The GRS sources are read-only, so use them only in data sources. The source `RIPE-NONAUTH` holds older route, route6, aut-num and as-set objects for resources outside the RIPE region. You can read them with data sources (set `source = "RIPE-NONAUTH"`) and import them. You cannot create new objects there. RIPE allows a change or a delete of an existing object, but the provider is not tested with them. A change of `source` replaces the object.

After an import, the state has no `source`. The provider reads the object from `default_source`. To import an object of another source, set `default_source` to that source for the import.

## Object keys

The `id` of a resource is the primary key as the RIPE API returns it. RIPE keys have no case, so an import ID in the wrong case still works. A `ripe_route` or `ripe_route6` has a key of two parts: the prefix and the origin AS, for example `192.0.2.0/24AS64496`. Use the `id` for import.

RIPE writes some keys in its own form. An `inetnum` prefix becomes a range such as `192.0.2.0 - 192.0.2.255`, and an `inet6num` gets the canonical form. An import stores the key in this form. Write the key in the configuration in the same form. If you do not, the first plan after the import shows a replace.

For `ripe_person`, `ripe_role` and `ripe_organisation`, do not set the key attribute. Then the provider asks the server to make the key, and `id` holds it. Use `id` in references. If you set `nic_hdl = "AUTO-1"`, the state keeps `AUTO-1` and not the real key. The value `AUTO-1XY` gives the handle the initials `XY`. A configured `AUTO-n` stays in the state, and an update sends the `id` in its place. A configuration with `AUTO-1` plans a replace after an import. RIPE does not let you use a deleted `nic-hdl` or organisation ID again, and a `person` and a `role` share one `nic-hdl` namespace. A new `organisation` needs the key `AUTO-1`.

Other keys follow RIPE name rules. An `irt` name starts with `IRT-`, and an organisation ID starts with `ORG-`. A set name needs an element with its type prefix: `AS-`, `RS-`, `RTRS-`, `PRNG-` or `FLTR-`. A hierarchical name such as `AS64496:AS-EXAMPLE` is allowed. A new `ripe_as_set` needs a hierarchical name, and its parent `aut-num` must exist. A `ripe_key_cert` has the key `PGPKEY-<id>`, or `AUTO-1` for an X.509 certificate. For `AUTO-1`, RIPE makes the key `X509-<n>`, and `id` holds it.

## Values

A `#` starts a comment in each value, and RIPE stores the comment apart from the value. RIPE removes comments from keys and from `source`. The attribute `org_name` accepts only ASCII characters. The attributes `address` and `reg_nr` accept only latin-1 characters. RIPE NCC sets most statuses of `inetnum`, `inet6num` and `aut-num`, all `org_type` values except `OTHER`, and `sponsoring_org`. The attributes `sponsoring_org` and the `status` of `ripe_aut_num` are computed only, and a configuration cannot set them. A change of `status` or `assignment_size` of a `ripe_inet6num` replaces the object.

In an attribute that RIPE splits at commas, for example `mnt_by` or `admin_c`, put each value in its own item. The plan rejects an item such as `"A-MNT, B-MNT"`. Free text such as `remarks` keeps its commas. The refresh ignores the RIPE conversions of a value (NFC form, soft hyphen, non-break space), but it shows a change of case in free text.

Objects with personal data are `ripe_person`, `ripe_role`, `ripe_organisation` and `ripe_irt`. The state holds `address`, `phone` and `e_mail` of these objects as plain strings. Protect the state.

A data source of `ripe_mntner` or `ripe_irt` reads real `auth` lines when the API key authorises the maintainer. The state then holds these lines as sensitive values.

## Checks and warnings

The plan checks stable RIPE rules before the apply. Examples are the two-letter `country`, one of `filter` and `mp_filter` in a `ripe_filter_set`, and the type element in a set name. These checks need no call to RIPE. RIPE can still reject a value at apply. The provider shows each RIPE warning as a Terraform warning, also when the call succeeds.

The provider does not retry a create after a connection error or a 5xx answer, because RIPE can finish the create anyway. In that case, import the object. RIPE can need up to 10 seconds to show a new object. So a refresh in the first 15 seconds after a create looks again once per second before it treats a 404 as a delete.

## Dependencies and delete

RIPE does not delete an object that another object references. A literal handle in a configuration, for example `admin_c = ["AA1-RIPE"]`, gives Terraform no order for the destroy. Use a reference such as `ripe_person.admin.id`, or use `depends_on`.

RIPE deletes an unreferenced `person`, `role`, `mntner` or `organisation` after 90 days. Terraform then plans a create. Only RIPE NCC can delete an object that has a RIPE NCC maintainer, or change its `org`. The `abuse_c` of an object must name a `role` that has `abuse_mailbox`. You can make the first `role` and `mntner` pair only together in the RIPE web UI.

## Limits and e-mail

Each apply that changes an object sends e-mail to `notify` and `mnt-nfy`. Each read of a `person` or `role` object counts against a daily limit of 1,000 for each IP address or account. At the limit, RIPE blocks all queries until midnight UTC. A refresh and a data source also read objects.

## Domains

A `ripe_domain` is one reverse zone. RIPE tests the name servers live when you create or change it. A create fails when a parent or a child domain exists. Use one object for each zone, for example with `for_each`.

```terraform
resource "ripe_domain" "zone" {
  for_each = toset(["2.0.192.in-addr.arpa", "100.51.198.in-addr.arpa"])

  domain  = each.key
  nserver = ["ns1.example.net", "ns2.example.net"]
  admin_c = [ripe_role.noc.id]
  tech_c  = [ripe_role.noc.id]
  mnt_by  = [ripe_mntner.example.id]
}
```

RIPE NCC CDS updates can change `ds_rdata` outside Terraform.

To bring objects that already exist under Terraform control, read the [import guide](guides/import).

## RPKI ROAs

The resource `ripe_roa` manages Route Origin Authorisations (ROAs) through the RIPE NCC RPKI Management API. This API is not the RIPE Database, and it uses its own key. Make the key in the LIR Portal. Set `rpki_api_key` or the environment variable `RIPE_RPKI_API_KEY`. Every `ripe_roa` call needs the key, also plan and refresh, because the API does not show ROAs without it.

The setting `rpki_endpoint` (environment variable `RIPE_RPKI_ENDPOINT`) defaults to the production API at `https://my.ripe.net/api/rpki`. RIPE NCC also has a pilot environment at `https://localcert.ripe.net/api/rpki`. Use the pilot to try the resource.

A ROA cannot change in place. A change of `asn`, `prefix` or `max_length` deletes the ROA and makes a new one. Set `max_length` only when you must. RFC 9319 advises against a maximal length that is longer than the prefix.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `api_key` (String, Sensitive) RIPE API key for HTTP Basic authentication. It is the Base64 string that RIPE shows when it makes the key. An API key is valid for at most one year, and you can limit it to one maintainer. Defaults to the environment variable RIPE_API_KEY. Write calls need an API key.
- `default_source` (String) Default source of the objects, for example RIPE or TEST. A resource can set its own source. Only RIPE and TEST accept writes. Defaults to the environment variable RIPE_SOURCE, then to RIPE.
- `endpoint` (String) Base URL of the RIPE Database REST API. It must be an https URL. Use https://rest-test.db.ripe.net for the TEST database. Defaults to the environment variable RIPE_ENDPOINT, then to https://rest.db.ripe.net.
- `passwords` (List of String, Sensitive, Deprecated) Maintainer passwords. The provider sends each password with every request. Defaults to the environment variable RIPE_PASSWORDS, a comma-separated list. Since release 1.121, the RIPE Database does not accept passwords. Use api_key.
- `rpki_api_key` (String, Sensitive) API key for the RPKI Management API. An LIR administrator makes it in the LIR Portal. Defaults to the environment variable RIPE_RPKI_API_KEY. The ripe_roa resource needs it for each call.
- `rpki_endpoint` (String) Base URL of the RIPE NCC RPKI Management API. It must be an https URL. Use https://localcert.ripe.net/api/rpki for the pilot environment. Defaults to the environment variable RIPE_RPKI_ENDPOINT, then to https://my.ripe.net/api/rpki.
