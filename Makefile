.PHONY: build test testacc generate docs lint templates

build:
	go build ./...

test:
	go test ./...

# Acceptance tests call the RIPE TEST database and need credentials.
testacc:
	TF_ACC=1 go test ./... -v -timeout 120m

generate:
	go generate ./...

docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-name ripe

lint:
	golangci-lint run

# Placeholder: task T2 adds the refetch of the RIPE metadata templates.
templates:
	@echo "not implemented yet (task T2)"
