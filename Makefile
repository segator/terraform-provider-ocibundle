GO ?= go
TF_CLI ?= tofu
FLUX_CLI ?= flux
GORELEASER ?= goreleaser
VERSION ?= dev

.PHONY: build fmt check integration spec-check release-check integration-flux

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/terraform-provider-ocibundle .

fmt:
	$(GO) fmt ./...

check:
	@test -z "$$($(GO) fmt ./...)" || (echo "Go formatting changed; review and commit it"; exit 1)
	$(GO) vet ./...
	$(GO) mod verify
	$(GO) build ./...

integration: build
	$(GO) run ./internal/acceptance -cli $(TF_CLI) -flux $(FLUX_CLI)

integration-flux: build
	$(GO) run ./internal/fluxacceptance -cli $(TF_CLI)

spec-check:
	OPENSPEC_TELEMETRY=0 npm run spec:check

release-check:
	$(GORELEASER) check
	$(GORELEASER) release --snapshot --clean --skip=publish,sign
