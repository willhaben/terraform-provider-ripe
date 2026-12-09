# terraform-provider-ripe

This is a Terraform provider for the RIPE Database. It uses the RIPE REST API. It will also manage RPKI ROAs.

The provider uses the Terraform Plugin Framework. Its registry address is `registry.terraform.io/willhaben/ripe`.

## Status

The provider is in development. It has no resources yet. Do not use it in production.

## Build and test

You need Go 1.27 or later. Run these commands in the repository root.

```sh
make build
make test
```

Acceptance tests call the RIPE TEST database. They need credentials. Run them with `make testacc`.

## Docs and lint

Run `make docs` to generate the docs. Run `make lint` to run golangci-lint.

## License

This project uses the Mozilla Public License 2.0. See `LICENSE`.
