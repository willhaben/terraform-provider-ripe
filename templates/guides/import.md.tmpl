---
page_title: "Import existing objects"
subcategory: "Guides"
description: |-
  Bring RIPE Database objects and RPKI ROAs under Terraform control.
---

# Import existing objects

This guide tells you how to bring RIPE Database objects and RPKI ROAs that already exist under Terraform control. It uses `import` blocks, which need Terraform 1.5 or later. Terraform can write the first configuration for you. You must review it before you apply anything.

## Prepare the provider

Set up the provider as the provider page describes. A read of a public object needs no credentials. A `ripe_roa` needs the RPKI API key for every call, also for a read. If the objects are not in the `RIPE` source, set `default_source` to the source of the objects before the import. See the section "Sources" on the provider page.

Try the steps on the TEST database first, if you can. Set `endpoint` to `https://rest-test.db.ripe.net` and `default_source` to `TEST`.

## Find the IDs

The import ID of an object is the primary key as the RIPE API returns it. The table shows the ID for each resource. All values are examples.

| Resource | Import ID |
| --- | --- |
| `ripe_aut_num` | `AS64496` |
| `ripe_as_set` | `AS64496:AS-EXAMPLE` |
| `ripe_route` | `192.0.2.0/24AS64496` |
| `ripe_route6` | `2001:db8::/32AS64496` |
| `ripe_route_set` | `RS-EXAMPLE` |
| `ripe_filter_set` | `FLTR-EXAMPLE` |
| `ripe_peering_set` | `PRNG-EXAMPLE` |
| `ripe_rtr_set` | `RTRS-EXAMPLE` |
| `ripe_inet_rtr` | `rtr1.example.net` |
| `ripe_inetnum` | `192.0.2.0 - 192.0.2.255` |
| `ripe_inet6num` | `2001:db8::/32` |
| `ripe_domain` | `2.0.192.in-addr.arpa` |
| `ripe_person` | `AA1-RIPE` (the `nic-hdl`) |
| `ripe_role` | `EX1-RIPE` (the `nic-hdl`) |
| `ripe_mntner` | `EXAMPLE-MNT` |
| `ripe_organisation` | `ORG-EX1-RIPE` |
| `ripe_irt` | `irt-EXAMPLE` |
| `ripe_key_cert` | `PGPKEY-AABBCCDD` |
| `ripe_roa` | `AS64496:192.0.2.0/24:24` (`ASN:prefix:maximal length`) |

A `ripe_route` and a `ripe_route6` have a key of two parts. The ID is the prefix and the origin AS with no separator. A `ripe_roa` ID has three parts that a colon separates. An IPv6 prefix adds more colons, for example `AS64496:2001:db8::/32:48`.

To find the objects of one maintainer, use an inverse query on `mnt-by` with the read-only RIPE search API. The request is `GET https://rest.db.ripe.net/search?inverse-attribute=mnt-by&query-string=<MNTNER>&type-filter=<type>&source=<source>`. Add the flag `no-referenced`. Without it, the answer also holds the objects that the results reference. Use `limit` and `offset` to read more than one page. The API answers with the status 404 when it finds no object. An answer with the status 200 can also have an `errormessages` element, so the script reads it. The primary key of each object is in `objects.object[].primary-key.attribute[]`. For a `route`, this list has two items, the prefix and the origin, and the ID is both values together.

This script prints one `import` block for each object of one type. It needs `curl` and `jq`. Call it with the maintainer and the RIPE object type, for example `./import-blocks.sh EXAMPLE-MNT aut-num`.

```shell
#!/usr/bin/env bash
set -euo pipefail
mntner=$1
type=$2
resource="ripe_${type//-/_}"
source=${RIPE_SOURCE:-RIPE}
page=100
offset=0
while :; do
  code=$(curl -sS -G https://rest.db.ripe.net/search \
    -H 'Accept: application/json' \
    --data-urlencode "query-string=${mntner}" \
    --data-urlencode "type-filter=${type}" \
    -d inverse-attribute=mnt-by -d "source=${source}" \
    -d flags=no-referenced -d flags=no-irt \
    -d "limit=${page}" -d "offset=${offset}" \
    -o page.json -w '%{http_code}')
  [ "$code" = 404 ] && break
  [ "$code" = 200 ] || { echo "RIPE search failed: HTTP ${code}" >&2; exit 1; }
  # a 200 answer can hold Error messages: print them and stop
  if jq -e '[.errormessages.errormessage[]? | select(.severity == "Error")] | length > 0' page.json >/dev/null; then
    jq -r '.errormessages.errormessage[] | select(.severity == "Error") | .text' page.json >&2
    exit 1
  fi
  # label of each block: the ID with every character that is not a letter or a digit replaced by an underscore
  jq -r --arg r "$resource" --arg t "$type" '
    .objects.object[] | select(.type == $t)
    | (.["primary-key"].attribute | map(.value) | join("")) as $id
    | "import {\n  to = \($r).\("o_" + ($id | gsub("[^A-Za-z0-9]"; "_")))\n  id = \($id | @json)\n}\n"' page.json
  [ "$(jq '.objects.object | length' page.json)" -lt "$page" ] && break
  offset=$((offset + page))
  sleep 1
done
rm -f page.json
```

The output looks like this.

```terraform
import {
  to = ripe_route.o_192_0_2_0_24AS64496
  id = "192.0.2.0/24AS64496"
}
```

Run the script once for each object type, and write the output to a `.tf` file, for example `imports.tf`. The script waits one second between two pages, to be kind to the public service.

To find ROAs, list them with the RPKI Management API. Use the key from the LIR Portal. The API answers with a JSON array. This command prints one `import` block for each ROA. If you set `rpki_endpoint`, use that URL in place of the production URL.

```shell
curl -sS -H "ncc-api-authorization: ${RIPE_RPKI_API_KEY}" \
  https://my.ripe.net/api/rpki/roas |
  jq -r '.[] | (.asn + ":" + .prefix + ":" + (.maximalLength | tostring)) as $id
    | "import {\n  to = ripe_roa.\("o_" + ($id | gsub("[^A-Za-z0-9]"; "_")))\n  id = \($id | @json)\n}\n"'
```

## Generate the configuration

Run a plan with the option `-generate-config-out`. Terraform reads each object and writes a resource block for it. The target file must not exist.

```shell
terraform plan -generate-config-out=generated.tf
```

Open `generated.tf` and review it. Move the blocks into your own files. The file has `null` for each attribute that the object does not use. Delete these lines to keep the configuration short. The file has no `id`, `created` or `last_modified`, because the provider sets them. Replace values with references where it makes sense, for example a reference to a `ripe_person` in place of a `nic-hdl` string. Then run `terraform plan` again. The plan must show each object as an import with no other change.

The generated file has `source`. Keep it when the object is not in your `default_source`. Otherwise you can delete it.

## Import the objects

Terraform imports the objects when you apply the plan. Import in this order, so that references stay valid and a failed step is easy to repair. First import the `ripe_mntner` objects. Then import `ripe_person` and `ripe_role` objects. Then import the other objects.

Run `terraform plan` and read it. Change the configuration until the plan shows no change for each object. Only then run `terraform apply`. If the plan has no change, the apply writes the state and sends nothing to RIPE.

You can also use the command `terraform import`. It needs a resource block that you wrote first, and it imports one object each time.

```shell
terraform import ripe_route.example '192.0.2.0/24AS64496'
```

## Known problems

RIPE stores some keys in its own form. An import stores the key as RIPE returns it, for example `192.0.2.0 - 192.0.2.255` for an `inetnum`, or the canonical form for an `inet6num`. Write the key in the configuration in this form. If you do not, the first plan after the import shows a replace.

The import does not read `auth`. The provider keeps `auth` from the state, and the state has none after an import. After the import of a `ripe_mntner` or `ripe_irt`, the plan fails with the error that `auth` is mandatory. You must add the attribute by hand. Use `auth` for lines that are not secret, for example `SSO <email>`. Use the write-only attribute `auth_wo` for lines that must stay out of the state. If you set `auth_wo`, also set `auth_wo_version`. The provider keeps `auth` from the state and never compares it with the answer of the API. An update replaces the full object. So list every `auth` line that the object must keep.

Do not use `AUTO-1` in the configuration of an imported `ripe_person`, `ripe_role` or `ripe_organisation`. After an import, the state has the real key. A configuration with `AUTO-1` plans a replace. Use the real key, for example `nic_hdl = "AA1-RIPE"`.

After an import, the state has no `source`, and the provider reads the object from `default_source`. If the object is in another source, set `default_source` to this source for the import, and set `source` on the resource.

A configuration that differs from the object plans an update. An update replaces the full object. So review each plan before you apply it. Look for attributes that you did not write down, for example `remarks`, `notify` or `mnt_routes`.

## Test your configuration

Test your own modules before you use them against production. You have two options.

The first option is the TEST database. Set `endpoint` to `https://rest-test.db.ripe.net` and `default_source` to `TEST`. Use an API key for a RIPE NCC Access account. The maintainer of each object must have an `auth` line `SSO <email>` for this account. Run `terraform apply` or `terraform test` with real calls. The TEST database is shared, so use no real data.

The second option needs no network. Use `mock_provider "ripe"` in a `terraform test` file (Terraform 1.7 or later). The mock gives each computed attribute a generated value. Use `override_resource` to set values that your checks need.

```terraform
mock_provider "ripe" {}

run "route_has_origin" {
  command = plan

  assert {
    condition     = ripe_route.example.origin == "AS64496"
    error_message = "The origin must be AS64496."
  }
}
```
