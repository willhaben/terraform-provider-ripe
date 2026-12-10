# terraform-provider-ripe

This is a Terraform provider for the RIPE Database and the RIPE NCC RPKI service. It uses the RIPE Database REST API and the RPKI Management API. It uses the Terraform Plugin Framework. Its registry address is `registry.terraform.io/willhaben/ripe`. It needs Terraform 1.11 or later.

## Features

The provider has a resource and a data source for each of these RIPE object types: `aut-num`, `as-set`, `route`, `route6`, `route-set`, `filter-set`, `peering-set`, `rtr-set`, `inet-rtr`, `inetnum`, `inet6num`, `domain`, `person`, `role`, `mntner`, `organisation`, `irt` and `key-cert`. The resource `ripe_roa` manages RPKI ROAs. The data source `ripe_object` reads an object of any type.

The provider authenticates with a RIPE API key. It supports ephemeral credentials and write-only `auth_wo` attributes, so secrets stay out of the state. It checks stable RIPE rules at plan time and shows RIPE warnings as Terraform warnings. The docs have a guide to import existing objects.

## Status

The provider is in development, and the major version is 0. Releases are not in the registry yet. Test the provider on the RIPE TEST database before you use it in production.

## Build and test

You need Go 1.27 or later. Run these commands in the repository root.

```sh
make build
make test
```

Acceptance tests call the RIPE TEST database. They need an API key. Run them with `make testacc`. The skill `.agents/skills/acceptance-tests/SKILL.md` has the settings.

## Docs and lint

Run `make docs` to generate the docs. Run `make lint` to run golangci-lint. The generated docs are in `docs/`. Do not edit them by hand.

## Contributing

Read `AGENTS.md` before you change the code. Add each user-visible change to `CHANGELOG.md`.

## License

This project uses the Mozilla Public License 2.0. See `LICENSE`.
