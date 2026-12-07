GO      ?= go
VERSION ?= $(shell cat VERSION)
LDFLAGS := -X main.version=$(VERSION)

export SS_TEST_DATABASE_URL ?= postgres://ss:ss@127.0.0.1:55432/ss?sslmode=disable

.PHONY: notices build test-db test race lint fmt vet vuln cover fuzz hooks ci sync-docs check-docs

DOCS_DIR ?= ../shadowsync-docs

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/ss-server ./cmd/ss-server

test-db:
	docker compose -f deploy/docker-compose.test.yml up -d --wait pg-test

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

lint:
	golangci-lint run

fmt:
	golangci-lint fmt

vuln:
	govulncheck ./...

cover:
	$(GO) test -coverpkg=./... -coverprofile=cover.out ./...
	$(GO) tool cover -func=cover.out | tail -1

FUZZTIME ?= 10s
fuzz:
	$(GO) test ./internal/api -run '^$$' -fuzz '^FuzzUnquoteETag$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/api -run '^$$' -fuzz '^FuzzVerifyZip$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/pki -run '^$$' -fuzz '^FuzzIdentityOf$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/storage -run '^$$' -fuzz '^FuzzCryptRoundTrip$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/pathnorm -run '^$$' -fuzz '^FuzzClean$$' -fuzztime $(FUZZTIME)

hooks:
	git config core.hooksPath .githooks

ci: vet build lint test

notices:
	go build -trimpath -o bin/ss-server-notices ./cmd/ss-server
	python3 scripts/third-party-notices.py bin/ss-server-notices THIRD_PARTY_NOTICES "ss-server (shadowsync-server)" \
		"Material for MkDocs (documentation site, embedded in the console)=$(firstword $(wildcard $(DOCS_DIR)/.venv/lib/python*/site-packages/mkdocs_material-*.dist-info/licenses/LICENSE))" \
		"Mermaid (documentation site, embedded in the console)=$(firstword $(wildcard $(DOCS_DIR)/docs/assets/javascripts/mermaid-*.LICENSE.txt))" \
		"Font Awesome Free (documentation site, embedded in the console)=scripts/fontawesome-notice.txt" \
		"Material Design Icons by Pictogrammers (documentation site, embedded in the console)=$(firstword $(wildcard $(DOCS_DIR)/.venv/lib/python*/site-packages/material/templates/.icons/material/LICENSE))" \
		"lunr (documentation site search, embedded in the console)=scripts/lunr-notice.txt" \
		"Simple Icons and Octicons (architecture diagram in docs/images and the documentation site)=scripts/diagram-icons-notice.txt"
	rm -f bin/ss-server-notices

sync-docs:
	rm -rf internal/console/docsite.new
	$(DOCS_DIR)/.venv/bin/mkdocs build --strict -q -f $(DOCS_DIR)/mkdocs.yml -d $(CURDIR)/internal/console/docsite.new
	rm -rf internal/console/docsite
	mv internal/console/docsite.new internal/console/docsite

check-docs:
	@newer=$$(find $(DOCS_DIR)/docs $(DOCS_DIR)/mkdocs.yml -type f -newer internal/console/docsite/index.html | head -1); \
	if [ -n "$$newer" ]; then echo "the console's docs are older than $$newer: run make sync-docs"; exit 1; fi
