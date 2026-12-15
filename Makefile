# Include toolbox tasks
include ./.toolbox.mk

# Run golangci-lint
lint: tb.golangci-lint
	$(TB_GOLANGCI_LINT) run

# Run golangci-lint --fix
fix-lint: tb.golangci-lint
	$(TB_GOLANGCI_LINT) run --fix

# Run go mod tidy
tidy:
	go mod tidy

# Run tests
test: tidy lint
	go test ./...  -coverprofile=coverage.out
	go tool cover -func=coverage.out

# Run static application security testing
.PHONY: sast
sast: tb.gosec
	$(TB_GOSEC) -quiet ./...

# Build the image and run the e2e tests against it
E2E_IMAGE ?= request-logger:e2e
.PHONY: e2e
e2e:
	docker build --build-arg VERSION=e2e -t $(E2E_IMAGE) .
	E2E_IMAGE=$(E2E_IMAGE) go test -v -count=1 ./e2e/...

release: tb.semver tb.goreleaser
	@version=$$($(TB_SEMVER)); \
	git tag -s $$version -m"Release $$version"; \
	git push origin $$version
	$(TB_GORELEASER) --clean --parallelism 2

test-release: tb.goreleaser
	$(TB_GORELEASER) --skip=publish --snapshot --clean
