---
page_title: "ripe Provider"
subcategory: ""
description: |-
    Manages objects in the RIPE Database. All settings are optional. Plan and validate need no credentials. Each credential can be an ephemeral value.
---

# ripe Provider

Manages objects in the RIPE Database. All settings are optional. Plan and validate need no credentials. Each credential can be an ephemeral value.

The provider has one resource for each object type that users can change in the RIPE Database. Each resource has every attribute of the RIPE object template. The provider uses the RIPE RESTful API. It needs Terraform 1.11 or later.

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

variable "ripe_password" {
  type      = string
  sensitive = true
}

# Every setting is optional. Each one has an environment variable as a fallback.
provider "ripe" {
  # Use the TEST database while you try the provider.
  endpoint       = "https://rest-test.db.ripe.net"
  default_source = "TEST"

  # An API key, a list of maintainer passwords, or both. Write calls need one of them.
  api_key   = var.ripe_api_key
  passwords = [var.ripe_password]

  # Only ripe_roa uses these settings. Use the RPKI pilot while you try the provider.
  rpki_endpoint = "https://localcert.ripe.net/api/rpki"
  rpki_api_key  = var.ripe_rpki_api_key
}
```

## Authentication

The provider supports two methods. You can use one of them or both. Plan, validate and read calls of public objects need no credentials. A create, update or delete call fails with an error when you set neither method.

The first method is an API key. Set `api_key` or the environment variable `RIPE_API_KEY`. The value is the Base64 string that RIPE shows when you make the key. The provider sends it with HTTP Basic authentication.

The second method is a list of maintainer passwords. Set `passwords` or the environment variable `RIPE_PASSWORDS`. The variable holds a comma-separated list. The provider sends each password with every request. A password needs no RIPE NCC Access account, so it is the easy way to use the TEST database.

A value in the configuration wins over the environment variable. The environment variable wins over the default.

## TEST database

Use the RIPE TEST database to try the provider. Set `endpoint` to `https://rest-test.db.ripe.net` and `default_source` to `TEST`. You can also set the environment variables `RIPE_ENDPOINT` and `RIPE_SOURCE`. The TEST database has its own maintainers. Write calls to the production database change real data.

## Ephemeral credentials

You can pass `api_key` and `passwords` as ephemeral values. This needs Terraform 1.10 or later. Terraform does not write ephemeral values to the plan or the state. The provider reads the values again in each phase and keeps none of them.

```terraform
ephemeral "vault_kv_secret_v2" "ripe" {
  mount = "secret"
  name  = "ripe"
}

provider "ripe" {
  api_key   = ephemeral.vault_kv_secret_v2.ripe.data["api_key"]
  passwords = [ephemeral.vault_kv_secret_v2.ripe.data["password"]]
}
```

An unknown credential does not cause an error at plan time. A call that needs the credential fails with an error that names the setting.

## Write-only attributes

The `auth` attribute of `ripe_mntner` and `ripe_irt` can hold a password hash, for example `MD5-PW $1$...`. A hash must not go into the state. Put secret lines in `auth_wo`, a write-only attribute. Terraform sends it to the provider during apply and never stores it. Write-only attributes need Terraform 1.11 or later. Older versions fail only when you set a write-only attribute.

Terraform cannot see a change in a write-only value. Change the number in `auth_wo_version` to update the object after you change `auth_wo`. Use `auth` for lines that are not secret, for example `SSO <email>`. Set at least one of `auth` and `auth_wo`. The server hides `auth` values on read, so the provider keeps `auth` from the state and does not compare it.

## Sources

Each object belongs to a source, for example `RIPE`, `RIPE-NONAUTH` or `TEST`. The setting `default_source` is the source for all resources that do not set their own `source`. A resource can set `source` to use another source. For example, set `source = "RIPE-NONAUTH"` on a `ripe_route` to manage a route object in the non-authoritative database. A change of `source` replaces the object.

After an import, the state has no `source`. The provider reads the object from `default_source`. To import an object of another source, set `default_source` to that source for the import.

## Object keys

The `id` of a resource is the primary key as the RIPE API returns it. A `ripe_route` or `ripe_route6` has a key of two parts: the prefix and the origin AS, for example `192.0.2.0/24AS64496`. Use the `id` for import.

For `ripe_person`, `ripe_role` and `ripe_organisation`, do not set the key attribute. Then the provider asks the server to make the key, and `id` holds it. A configuration with `AUTO-1` plans a replace after an import.

To bring objects that already exist under Terraform control, read the [import guide](guides/import).

## RPKI ROAs

The resource `ripe_roa` manages Route Origin Authorisations (ROAs) through the RIPE NCC RPKI Management API. This API is not the RIPE Database, and it uses its own key. Make the key in the LIR Portal. Set `rpki_api_key` or the environment variable `RIPE_RPKI_API_KEY`. Every `ripe_roa` call needs the key, also plan and refresh, because the API does not show ROAs without it.

The setting `rpki_endpoint` (environment variable `RIPE_RPKI_ENDPOINT`) defaults to the production API at `https://my.ripe.net/api/rpki`. RIPE NCC also has a pilot environment at `https://localcert.ripe.net/api/rpki`. Use the pilot to try the resource.

A ROA cannot change in place. A change of `asn`, `prefix` or `max_length` deletes the ROA and makes a new one. Set `max_length` only when you must. RFC 9319 advises against a maximal length that is longer than the prefix.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `api_key` (String, Sensitive) RIPE API key for HTTP Basic authentication. It is the Base64 string that RIPE shows when it makes the key. Defaults to the environment variable RIPE_API_KEY. Write calls need an API key or a password.
- `default_source` (String) Default source of the objects, for example RIPE or TEST. A resource can set its own source. Defaults to the environment variable RIPE_SOURCE, then to RIPE.
- `endpoint` (String) Base URL of the RIPE Database REST API. It must be an https URL. Use https://rest-test.db.ripe.net for the TEST database. Defaults to the environment variable RIPE_ENDPOINT, then to https://rest.db.ripe.net.
- `passwords` (List of String, Sensitive) Maintainer passwords. The provider sends each password with every request. Defaults to the environment variable RIPE_PASSWORDS, a comma-separated list. Write calls need an API key or a password.
- `rpki_api_key` (String, Sensitive) API key for the RPKI Management API. An LIR administrator makes it in the LIR Portal. Defaults to the environment variable RIPE_RPKI_API_KEY. The ripe_roa resource needs it for each call.
- `rpki_endpoint` (String) Base URL of the RIPE NCC RPKI Management API. It must be an https URL. Use https://localcert.ripe.net/api/rpki for the pilot environment. Defaults to the environment variable RIPE_RPKI_ENDPOINT, then to https://my.ripe.net/api/rpki.
