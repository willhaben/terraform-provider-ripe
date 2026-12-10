.PHONY: build test testacc generate docs examples lint templates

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

examples:
	./scripts/validate-examples.sh

lint:
	golangci-lint run

TEMPLATE_TYPES = aut-num as-set route route6 route-set filter-set peering-set rtr-set inet-rtr inetnum inet6num domain person role mntner organisation irt key-cert

# Read-only GETs, at most one request per second. jq pretty-prints and keeps the output stable.
templates:
	@mkdir -p internal/gen/templates
	@for t in $(TEMPLATE_TYPES); do \
		echo "fetch $$t"; \
		curl -fsS -H 'Accept: application/json' "https://rest.db.ripe.net/metadata/templates/$$t" | jq . > internal/gen/templates/$$t.json.tmp && mv internal/gen/templates/$$t.json.tmp internal/gen/templates/$$t.json || exit 1; \
		sleep 1; \
	done
