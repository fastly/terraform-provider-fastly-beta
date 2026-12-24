GO_BIN ?= go

PKG_NAME := fastly
FULL_PKG_NAME := github.com/fastly/terraform-provider-$(PKG_NAME)-beta
VERSION_PLACEHOLDER := version.Version
VERSION := $(shell git describe --tags --always)
VERSION_SHORT := $(shell git describe --tags --always --abbrev=0 2>/dev/null || echo v0.0.0)
DOCS_PROVIDER_VERSION := $(subst v,,$(VERSION_SHORT))
BIN_DIR := $(CURDIR)/bin
BINARY := $(BIN_DIR)/terraform-provider-$(PKG_NAME)-beta_$(VERSION)
MIGRATOR_BINARY := $(BIN_DIR)/fastly-tf-migrate
OVERRIDES_FILE := $(BIN_DIR)/developer_overrides.tfrc

GOLANGCI_LINT_VERSION := v2.12.2
GOLANGCI_LINT := $(BIN_DIR)/golangci-lint

.PHONY: fmt build build-migrator dev-overrides clean test-unit test-migrator test-acc test-baseline generate-docs validate-docs docs test-lifecycle-cdn test-lifecycle-compute test-lifecycle test-migration-vcl test-migration-vcl-resume test-migration-vcl-blocked test-migration-compute test-migration-compute-resume test-migration-compute-blocked test-migration-ngwaf test-migration-products test-migration-schemas test-migration-references test-migration-other-providers test-migration-domains test-migration-compute-acl test-migration-configstore-entries-config test-migration-configstore-entries-live test-migration-cdn-acl-entries-config test-migration-cdn-acl-entries-live test-migration-dictionary-items-config test-migration-dictionary-items-live test-migration-compute-acl-entries-config test-migration-compute-acl-entries-live test-migration-compute-acl-unmanaged-live test-migration-backend-tls test-migration-logging-tls-config test-migration-logging-storage-config test-migration-data-sources-config test-migration-logging-storage-live test-migration-logging-remaining-config test-migration-logging-remaining-live test-migration-fos-live test-migration-compute-newrelicotlp-live test-migration-compute-logging-live test-migration-compute-fos-live test-migration-snippets-config test-migration-snippets test-migration-rate-limiter-config test-migration-rate-limiter-live test-migration-cdn-containers-config test-migration-cdn-containers-live test-migration-traffic-config test-migration-traffic test-migration-settings test-migration-settings-defaults test-migration-backend-iam-config test-migration-backend-iam-live lint install-linter check-linter-version release-check help

help:
	@echo "Available targets:"
	@echo "  make build                   - Format code and build provider binary"
	@echo "  make build-migrator          - Format code and build fastly-tf-migrate"
	@echo "  make fmt                     - Format Go code"
	@echo "  make lint                    - Run golangci-lint"
	@echo "  make clean                   - Remove build artifacts"
	@echo "  make docs                    - Generate and validate provider documentation from templates"
	@echo "  make test-unit               - Run unit tests"
	@echo "  make test-migrator           - Run migration CLI and migration package unit tests"
	@echo "  make test-acc                - Run acceptance tests without Go test caching (requires FASTLY_API_TOKEN)"
	@echo "                                 Add KEYWORD=<word> to only run tests whose name matches <word>"
	@echo "                                 (KEYWORD is passed through to 'go test -run' as a regular expression,"
	@echo "                                 not a literal substring, so characters like . * + [ ] are special)"
	@echo "                                 Add PARALLEL=<n> to cap concurrent tests, TIMEOUT=<dur> to override the 30m default"
	@echo "  make test-baseline           - Run the baseline regression suite, ~2.5m (requires FASTLY_API_TOKEN)"
	@echo "                                 See 'Baseline Regression Suite' in TESTING.md"
	@echo "  make test-migration-product-identities - Verify indexed product imports against a local HTTP backend and mock Fastly API"
	@echo "  make test-migration-products - Run all CDN product migration E2E tests (requires FASTLY_API_TOKEN)"
	@echo "                                 Add SCENARIO=simple:domain_inspector to test one product"
	@echo "  make test-lifecycle-cdn      - Run CDN lifecycle tests (requires FASTLY_API_TOKEN)"
	@echo "  make test-lifecycle-compute  - Run Compute lifecycle tests (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-schemas  - Verify published SDKv2 state decoder compatibility (no API token)"
	@echo "  make test-migration-references - Run live module/reference migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-other-providers - Run live migration with hashicorp/random alongside Fastly (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-domains  - Run live standalone domain migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-dictionary-items-config - Validate same-address dictionary upgrades and forgets offline"
	@echo "  make test-migration-dictionary-items-live - Exercise all dictionary ownership modes with a test account"
	@echo "  make test-migration-cdn-acl-entries-config - Verify CDN ACL entries migrations against a local HTTPS fixture"
	@echo "  make test-migration-cdn-acl-entries-live - Verify CDN ACL ownership on test services (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-configstore-entries-config - Verify Config Store transitions against a local HTTPS fixture"
	@echo "  make test-migration-configstore-entries-live - Verify Config Store ownership on test stores (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-compute-acl-entries-config - Validate migrated Compute ACL entries offline"
	@echo "  make test-migration-compute-acl-entries-live - Exercise Compute ACL ownership with a test account"
	@echo "  make test-migration-compute-acl-unmanaged-live - Verify false and omitted Compute ACL ownership on test ACLs"
	@echo "  make test-migration-compute-acl - Run live fastly_compute_acl state move test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-backend-tls - Run live CDN/Compute backend TLS migration (requires FASTLY_API_TOKEN and openssl)"
	@echo "  make test-migration-logging-tls-config - Validate CDN/Compute logging migration golden HCL (no API token)"
	@echo "  make test-migration-logging-storage-config - Validate CDN/Compute storage logging migration HCL (no API token)"
	@echo "  make test-migration-data-sources-config - Validate migrated data source references offline (no API token)"
	@echo "  make test-migration-logging-remaining-config - Validate 14 CDN VCL-07 endpoints with local target provider (no API token)"
	@echo "  make test-migration-logging-remaining-live - Run opt-in live Papertrail CDN migration test"
	@echo "  make test-migration-fos-live - Run opt-in live FOS CDN migration test (requires entitlement and test bucket)"
	@echo "  make test-migration-compute-newrelicotlp-live - Run opt-in live Compute New Relic OTLP migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-compute-logging-live - Run opt-in live Compute credential logging migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-compute-fos-live - Run opt-in live FOS Compute migration test (requires entitlement and test bucket)"
	@echo "  make test-migration-logging-storage-live - Run live S3 CDN/Compute migrations (FASTLY_API_TOKEN only; dummy S3 credentials, no delivery)"
	@echo "  make test-migration-snippets-config - Validate migrated custom VCL and snippet HCL offline"
	@echo "  make test-migration-snippets - Run live custom VCL and snippet migration (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-rate-limiter-config - Validate migrated rate limiter fixtures offline"
	@echo "  make test-migration-rate-limiter-live - Run the entitled Edge Rate Limiting migration scenario"
	@echo "  make test-migration-cdn-containers-config - Validate CDN ACL and dictionary state moves offline"
	@echo "  make test-migration-cdn-containers-live - Migrate test service ACLs and dictionaries (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-backend-iam-config - Validate migrated backend IAM fixtures offline"
	@echo "  make test-migration-backend-iam-live - Run the live VCL backend IAM migration scenario (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-traffic-config - Validate migrated CDN traffic-block test configurations (no API token)"
	@echo "  make test-migration-traffic  - Run VCL -> CDN Auto live traffic-block migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-settings-defaults - Run VCL -> CDN Auto live test with service settings written at their default values (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-settings - Run VCL -> CDN Auto live service settings and reference migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-vcl      - Run VCL -> CDN Auto live migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-vcl-resume - Run the VCL migration, resuming after --write and after a discarded plan (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-vcl-blocked - Run the VCL migration after a blocked attempt leaves the live project unchanged (requires FASTLY_API_TOKEN)"
	@echo "                                 Tests only VCL service state move; no product entitlements"
	@echo "  make test-migration-compute  - Run Compute -> Compute Auto live migration test (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-compute-resume - Run the Compute migration, resuming after --write and after a discarded plan (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-compute-blocked - Run the Compute migration after a blocked attempt leaves the live project unchanged (requires FASTLY_API_TOKEN)"
	@echo "  make test-migration-ngwaf    - Run NGWAF live migration test through the CLI (requires FASTLY_API_TOKEN)"
	@echo "  make test-lifecycle          - Run all lifecycle tests (requires FASTLY_API_TOKEN)"
	@echo "  make release-check           - Run build, unit tests, migrator build, lint, test-baseline, and docs (requires FASTLY_API_TOKEN)"

fmt:
	@echo "==> Formatting Go code..."
	@$(GO_BIN) fmt ./...

build: fmt
	@echo "==> Building provider binary..."
	@mkdir -p $(BIN_DIR)
	@$(GO_BIN) build -ldflags="-X $(FULL_PKG_NAME)/internal/$(VERSION_PLACEHOLDER)=$(VERSION)" -o $(BINARY)
	@$(MAKE) --no-print-directory dev-overrides

build-migrator: fmt
	@echo "==> Building fastly-tf-migrate..."
	@mkdir -p $(BIN_DIR)
	@$(GO_BIN) build -ldflags="-X $(FULL_PKG_NAME)/internal/$(VERSION_PLACEHOLDER)=$(VERSION)" -o $(MIGRATOR_BINARY) ./cmd/fastly-tf-migrate

dev-overrides:
	@echo "==> Generating Terraform CLI development overrides..."
	@sh -c "'$(CURDIR)/scripts/generate-dev-overrides.sh'"

clean:
	@echo "==> Cleaning build artifacts..."
	@rm -rf $(BIN_DIR)

lint: install-linter check-linter-version
	@echo "==> Running golangci-lint --fix..."
	@$(GOLANGCI_LINT) run --fix --verbose

install-linter:
	@echo "==> Installing golangci-lint $(GOLANGCI_LINT_VERSION)..."
	@mkdir -p $(BIN_DIR)
	@GOBIN=$(BIN_DIR) $(GO_BIN) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

check-linter-version:
	@echo "==> Checking golangci-lint version..."
	@EXPECTED="$(GOLANGCI_LINT_VERSION)"; \
	EXPECTED=$${EXPECTED#v}; \
	INSTALLED=$$($(GOLANGCI_LINT) version --short); \
	if [ "$$INSTALLED" != "$$EXPECTED" ]; then \
		echo "Expected golangci-lint v$$EXPECTED but found $$INSTALLED"; \
		exit 1; \
	fi

test-unit:
	@echo "==> Running unit tests..."
	@$(GO_BIN) test ./internal/... ./cmd/...

test-migrator:
	@echo "==> Running migration CLI unit tests..."
	@$(GO_BIN) test ./cmd/fastly-tf-migrate ./internal/migration/...

TIMEOUT ?= 30m

test-acc:
	@echo "==> Running acceptance tests..."
	@echo "    Note: This requires FASTLY_API_TOKEN to be set"
	@TF_ACC=1 $(GO_BIN) test -count=1 -v -timeout $(TIMEOUT) ./internal/acceptance_tests -run 'TestAcc.*$(KEYWORD)' $(if $(PARALLEL),-parallel $(PARALLEL))

# One canonical happy-path test per resource family/feature, picked to fail fast (~2.5m)
# on a broken build without running the full acceptance suite. See "Baseline regression
# suite" in TESTING.md for the criteria used to decide whether a new test belongs here.
empty :=
space := $(empty) $(empty)

BASELINE_TEST_NAMES := \
	TestAccProvider_ConfigureWithAPIToken \
	TestAccFastlyServiceCDN_basic \
	TestAccFastlyServiceCompute_basic \
	TestAccFastlyServiceCDNAuto_basic \
	TestAccFastlyServiceComputeAuto_basic \
	TestAccFastlyServiceBackend_basic \
	TestAccFastlyServiceDomain_basic \
	TestAccFastlyDomain_basic \
	TestAccFastlyACL_basic \
	TestAccFastlyKVStore_basic \
	TestAccFastlyDNSZone_basic \
	TestAccFastlyServiceLoggingS3_basic \
	TestAccFastlyServiceCDNAuto_withLoggingS3 \
	TestAccFastlyProductEnablement_cdnBasic \
	TestAccFastlyProductEnablement_computeBasic \
	TestAccFastlyServiceResourceLink_ACL \
	TestAccFastlyRoutingConfigAuto_basic \
	TestAccFastlyRoutingConfigDomainLink_basic

BASELINE_TESTS := $(subst $(space),|,$(addsuffix $$,$(BASELINE_TEST_NAMES)))

test-baseline:
	@echo "==> Verifying baseline test names resolve..."
	@found="$$($(GO_BIN) test ./internal/acceptance_tests -list '$(BASELINE_TESTS)' 2>/dev/null)"; \
	missing=0; \
	for name in $(BASELINE_TEST_NAMES); do \
		if ! printf '%s\n' "$$found" | grep -qx "$$name"; then \
			echo "ERROR: baseline test $$name not found in ./internal/acceptance_tests (renamed or deleted?)" >&2; \
			missing=1; \
		fi; \
	done; \
	if [ "$$missing" -eq 1 ]; then exit 1; fi
	@echo "==> Running baseline regression suite..."
	@echo "    Note: This requires FASTLY_API_TOKEN to be set"
	@TF_ACC=1 $(GO_BIN) test -count=1 -v -timeout 5m ./internal/acceptance_tests -run '$(BASELINE_TESTS)'

generate-docs:
	@echo "==> Generating Terraform Registry documentation..."
	@$(GO_BIN) tool -modfile=tools/go.mod tfplugindocs generate --provider-name $(PKG_NAME)
	@find docs -name '*.md' -exec sed -i.bak '/^<!-- schema generated by tfplugindocs -->$$/d' {} +
	@find docs -name '*.bak' -delete

validate-docs:
	@echo "==> Validating Terraform Registry documentation..."
	@$(GO_BIN) tool -modfile=tools/go.mod tfplugindocs validate --provider-name $(PKG_NAME)

docs: generate-docs validate-docs

# Opt-in registry-schema verification (no live resources).
test-migration-schemas:
	@echo "==> Verifying published SDKv2 provider state schemas..."
	@./scripts/test-migration-state-schemas/run.sh

test-migration-references:
	@echo "==> Running live module/reference migration acceptance test..."
	@./scripts/test-migration-references/run.sh

test-migration-other-providers:
	@echo "==> Running live migration with another Terraform provider in the project..."
	@echo "    Note: Creates/destroys real Fastly services; requires FASTLY_API_TOKEN"
	@./scripts/test-migration-other-providers/run.sh

test-migration-domains:
	@echo "==> Running live standalone domain migration acceptance test..."
	@echo "    Note: Creates/destroys real Fastly services and domains; requires FASTLY_API_TOKEN"
	@./scripts/test-migration-domains/run.sh

test-migration-dictionary-items-config:
	@./scripts/test-migration-dictionary-items/validate.sh

test-migration-dictionary-items-live:
	@./scripts/test-migration-dictionary-items/live.sh true
	@./scripts/test-migration-dictionary-items/live.sh false
	@./scripts/test-migration-dictionary-items/live.sh omitted

test-migration-cdn-acl-entries-config:
	@./scripts/test-migration-cdn-acl-entries/validate.sh

test-migration-cdn-acl-entries-live:
	@./scripts/test-migration-cdn-acl-entries/live.sh true
	@./scripts/test-migration-cdn-acl-entries/live.sh false
	@./scripts/test-migration-cdn-acl-entries/live.sh omitted

test-migration-configstore-entries-config:
	@./scripts/test-migration-configstore-entries/validate.sh

test-migration-configstore-entries-live:
	@./scripts/test-migration-configstore-entries/live.sh true
	@./scripts/test-migration-configstore-entries/live.sh false
	@./scripts/test-migration-configstore-entries/live.sh omitted

test-migration-compute-acl-entries-config:
	@./scripts/test-migration-compute-acl-entries/validate.sh

test-migration-compute-acl-entries-live:
	@./scripts/test-migration-compute-acl-entries/live.sh

test-migration-compute-acl-unmanaged-live:
	@./scripts/test-migration-compute-acl-entries/live.sh false
	@./scripts/test-migration-compute-acl-entries/live.sh omitted

test-migration-compute-acl:
	@echo "==> Running live fastly_compute_acl state move test..."
	@echo "    Note: Creates/destroys a real Fastly Compute ACL; requires FASTLY_API_TOKEN"
	@./scripts/test-migration-compute-acl/run.sh
test-migration-backend-tls:
	@echo "==> Running live CDN/Compute backend TLS migration acceptance test..."
	@MIGRATION_TEST_BACKEND_TLS=true ./scripts/test-migration-references/run.sh

test-migration-logging-tls-config:
	@./scripts/test-migration-logging-tls/validate.sh

# Opt-in API-backed migration tests; not part of routine CI.
test-migration-logging-remaining-live:
	@./scripts/test-migration-logging-remaining/live.sh papertrail

test-migration-fos-live:
	@./scripts/test-migration-logging-remaining/live.sh fos

test-migration-compute-newrelicotlp-live:
	@./scripts/test-migration-logging-remaining/live.sh compute-newrelicotlp

test-migration-compute-logging-live:
	@./scripts/test-migration-logging-remaining/live.sh compute-logging

test-migration-compute-fos-live:
	@./scripts/test-migration-logging-remaining/live.sh compute-fos

test-migration-logging-remaining-config:
	@./scripts/test-migration-logging-remaining/validate.sh

test-migration-data-sources-config:
	@./scripts/test-migration-data-sources/validate.sh

test-migration-logging-storage-config:
	@./scripts/test-migration-logging-storage/validate.sh

# Opt-in Fastly API-backed migration; not part of routine unit/CI suites.
# Uses public dummy S3 credentials (does not test successful log delivery).
# Run both service families; make stops immediately if either fails.
test-migration-logging-storage-live:
	@./scripts/test-migration-logging-storage/live.sh cdn
	@./scripts/test-migration-logging-storage/live.sh compute

test-migration-snippets-config:
	@./scripts/test-migration-snippets/validate.sh

test-migration-snippets:
	@VCL_MIGRATION_SCENARIO=snippets ./scripts/test-migration-vcl/run.sh

test-migration-rate-limiter-config:
	@./scripts/test-migration-traffic/validate.sh rate_limiter

test-migration-rate-limiter-live:
	@VCL_MIGRATION_SCENARIO=rate_limiter ./scripts/test-migration-vcl/run.sh

test-migration-cdn-containers-config:
	@./scripts/test-migration-traffic/validate.sh cdn_containers

test-migration-cdn-containers-live:
	@VCL_MIGRATION_SCENARIO=cdn_containers ./scripts/test-migration-vcl/run.sh

test-migration-traffic-config:
	@./scripts/test-migration-traffic/validate.sh

test-migration-backend-iam-config:
	@./scripts/test-migration-traffic/validate.sh backend_iam

test-migration-backend-iam-live:
	@VCL_MIGRATION_SCENARIO=iam ./scripts/test-migration-vcl/run.sh

# Opt-in live migration tests: not part of routine CI or release-check.
test-migration-vcl:
	@echo "==> Running VCL -> CDN Auto live migration acceptance test (no products)..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@./scripts/test-migration-vcl/run.sh

test-migration-vcl-resume:
	@echo "==> Running VCL -> CDN Auto live migration resumed after interruptions..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@MIGRATION_RESUME=true ./scripts/test-migration-vcl/run.sh

test-migration-vcl-blocked:
	@echo "==> Running VCL -> CDN Auto live migration after a blocked attempt..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@MIGRATION_BLOCKED=true ./scripts/test-migration-vcl/run.sh

test-migration-traffic:
	@echo "==> Running VCL -> CDN Auto live traffic-block migration acceptance test..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@VCL_MIGRATION_SCENARIO=traffic ./scripts/test-migration-vcl/run.sh

test-migration-settings-defaults:
	@echo "==> Running VCL -> CDN Auto live default-valued service settings migration acceptance test..."
	@VCL_MIGRATION_SCENARIO=settings_defaults ./scripts/test-migration-vcl/run.sh

test-migration-settings:
	@echo "==> Running VCL -> CDN Auto live service settings migration acceptance test..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@VCL_MIGRATION_SCENARIO=settings ./scripts/test-migration-vcl/run.sh

.PHONY: test-migration-product-identities
test-migration-product-identities:
	@echo "==> Verifying product imports against local and HTTP Terraform backends..."
	@echo "    Requires Go, Terraform 1.8+, jq and Bash. Uses a local Fastly mock and needs no Fastly token."
	@./scripts/test-migration-products/import-identities.sh

test-migration-products:
	@echo "==> Running CDN product migration E2E tests (scenario: $(or $(SCENARIO),all))..."
	@echo "    Note: Creates/destroys real Fastly resources; requires FASTLY_API_TOKEN and product entitlements"
	@./scripts/test-migration-products/run.sh '$(or $(SCENARIO),all)'

# Opt-in live migration test: not part of routine CI or release-check.
test-migration-ngwaf:
	@echo "==> Running NGWAF live migration acceptance test through fastly-tf-migrate..."
	@echo "    Note: Creates/destroys real NGWAF objects, some account-wide; requires FASTLY_API_TOKEN"
	@NGWAF_MIGRATION_MODE=cli ./scripts/test-migration-state-schemas/run-ngwaf.sh

# Opt-in live migration test: not part of routine CI or release-check.
test-migration-compute:
	@echo "==> Running Compute -> Compute Auto live migration acceptance test..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@./scripts/test-migration-compute/run.sh

# Opt-in live migration test: not part of routine CI or release-check.
test-migration-compute-resume:
	@echo "==> Running Compute -> Compute Auto live migration resumed after interruptions..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@MIGRATION_RESUME=true ./scripts/test-migration-compute/run.sh

# Opt-in live migration test: not part of routine CI or release-check.
test-migration-compute-blocked:
	@echo "==> Running Compute -> Compute Auto live migration after a blocked attempt..."
	@echo "    Note: Creates/destroys a real Fastly test service; requires FASTLY_API_TOKEN"
	@MIGRATION_BLOCKED=true ./scripts/test-migration-compute/run.sh

test-lifecycle-cdn:
	@echo "==> Running CDN lifecycle tests..."
	@echo "    Note: This requires FASTLY_API_TOKEN to be set"
	@./scripts/test-lifecycle-cdn/run.sh

test-lifecycle-compute:
	@echo "==> Running Compute lifecycle tests..."
	@echo "    Note: This requires FASTLY_API_TOKEN to be set"
	@./scripts/test-lifecycle-compute/run.sh

test-lifecycle:
	@echo "==> Running full lifecycle test suite (CDN + Compute)"
	@echo "    Note: This requires FASTLY_API_TOKEN to be set"
	@cdn_status=0; compute_status=0; \
	cdn_start=$$(date +%s); \
	./scripts/test-lifecycle-cdn/run.sh || cdn_status=$$?; \
	cdn_end=$$(date +%s); \
	compute_start=$$(date +%s); \
	./scripts/test-lifecycle-compute/run.sh || compute_status=$$?; \
	compute_end=$$(date +%s); \
	echo ""; \
	echo "==================================================================="; \
	echo "  Lifecycle Test Summary"; \
	echo "==================================================================="; \
	if [ $$cdn_status -eq 0 ]; then \
		printf "  %-28s %-6s (%ss)\n" "CDN service lifecycle" "PASS" "$$((cdn_end - cdn_start))"; \
	else \
		printf "  %-28s %-6s (%ss, exit %s)\n" "CDN service lifecycle" "FAIL" "$$((cdn_end - cdn_start))" "$$cdn_status"; \
	fi; \
	if [ $$compute_status -eq 0 ]; then \
		printf "  %-28s %-6s (%ss)\n" "Compute service lifecycle" "PASS" "$$((compute_end - compute_start))"; \
	else \
		printf "  %-28s %-6s (%ss, exit %s)\n" "Compute service lifecycle" "FAIL" "$$((compute_end - compute_start))" "$$compute_status"; \
	fi; \
	echo "==================================================================="; \
	if [ $$cdn_status -eq 0 ] && [ $$compute_status -eq 0 ]; then \
		echo "  Result: ALL LIFECYCLE TESTS PASSED"; \
		echo "==================================================================="; \
		exit 0; \
	else \
		echo "  Result: LIFECYCLE TESTS FAILED"; \
		echo "==================================================================="; \
		exit 1; \
	fi

release-check:
	@echo "==> Running release check..."
	@build_status=0; unit_status=0; lint_status=0; baseline_status=0; docs_status=0; \
	build_start=$$(date +%s); \
	$(MAKE) --no-print-directory build || build_status=$$?; \
	build_end=$$(date +%s); \
	unit_start=$$(date +%s); \
	{ $(MAKE) --no-print-directory test-unit && $(MAKE) --no-print-directory build-migrator; } || unit_status=$$?; \
	unit_end=$$(date +%s); \
	lint_start=$$(date +%s); \
	$(MAKE) --no-print-directory lint || lint_status=$$?; \
	lint_end=$$(date +%s); \
	baseline_start=$$(date +%s); \
	$(MAKE) --no-print-directory test-baseline || baseline_status=$$?; \
	baseline_end=$$(date +%s); \
	docs_start=$$(date +%s); \
	$(MAKE) --no-print-directory docs || docs_status=$$?; \
	docs_end=$$(date +%s); \
	echo ""; \
	echo "==================================================================="; \
	echo "  Release Check Summary"; \
	echo "==================================================================="; \
	if [ $$build_status -eq 0 ]; then \
		printf "  %-28s %-2s (%ss)\n" "Build" "✓" "$$((build_end - build_start))"; \
	else \
		printf "  %-28s %-2s (%ss, exit %s)\n" "Build" "✗" "$$((build_end - build_start))" "$$build_status"; \
	fi; \
	if [ $$unit_status -eq 0 ]; then \
		printf "  %-28s %-2s (%ss)\n" "Unit tests + migrator build" "✓" "$$((unit_end - unit_start))"; \
	else \
		printf "  %-28s %-2s (%ss, exit %s)\n" "Unit tests + migrator build" "✗" "$$((unit_end - unit_start))" "$$unit_status"; \
	fi; \
	if [ $$lint_status -eq 0 ]; then \
		printf "  %-28s %-2s (%ss)\n" "Lint" "✓" "$$((lint_end - lint_start))"; \
	else \
		printf "  %-28s %-2s (%ss, exit %s)\n" "Lint" "✗" "$$((lint_end - lint_start))" "$$lint_status"; \
	fi; \
	if [ $$baseline_status -eq 0 ]; then \
		printf "  %-28s %-2s (%ss)\n" "Baseline tests" "✓" "$$((baseline_end - baseline_start))"; \
	else \
		printf "  %-28s %-2s (%ss, exit %s)\n" "Baseline tests" "✗" "$$((baseline_end - baseline_start))" "$$baseline_status"; \
	fi; \
	if [ $$docs_status -eq 0 ]; then \
		printf "  %-28s %-2s (%ss)\n" "Docs" "✓" "$$((docs_end - docs_start))"; \
	else \
		printf "  %-28s %-2s (%ss, exit %s)\n" "Docs" "✗" "$$((docs_end - docs_start))" "$$docs_status"; \
	fi; \
	echo "==================================================================="; \
	if [ $$build_status -eq 0 ] && [ $$unit_status -eq 0 ] && [ $$lint_status -eq 0 ] && [ $$baseline_status -eq 0 ] && [ $$docs_status -eq 0 ]; then \
		echo "  Result: RELEASE CHECK PASSED"; \
		echo "==================================================================="; \
		exit 0; \
	else \
		echo "  Result: RELEASE CHECK FAILED"; \
		echo "==================================================================="; \
		exit 1; \
	fi
