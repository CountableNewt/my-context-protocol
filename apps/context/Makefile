.PHONY: build test check install release release-build release-publish release-formula
VERSION ?= dev
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
GO ?= go
export GO
RELEASE_SOURCE ?= $(shell git rev-parse HEAD)
RELEASE_DIR ?= $(CURDIR)/.releases/$(VERSION)
RELEASE_BLOB_BASE_URL ?= https://1dv5ugli6mhtnycx.public.blob.vercel-storage.com
RELEASE_SCOPE ?= sam-clemente-s-team
build:
	sh scripts/build.sh "$(VERSION)"
test:
	$(GO) test -race ./...
	$(GO) build -o bin/myctx .
	MYCTX_BINARY="$(CURDIR)/bin/myctx" python3 -m unittest discover -s Tests -v
check:
	@test -z "$$($(GO) fmt ./...)" || (echo 'Run go fmt ./...'; exit 1)
	$(GO) vet ./...
install:
	sh scripts/install.sh "$(BINDIR)" "$(VERSION)"

# Run in order, including under make -j. Publication verifies local archives and
# existing remote objects before emitting the checksum-pinned tap formula.
release:
	$(MAKE) release-build
	$(MAKE) release-publish
	$(MAKE) release-formula
release-build:
	python3 scripts/release.py build --version "$(VERSION)" --source-commit "$(RELEASE_SOURCE)" --output "$(RELEASE_DIR)"
release-publish:
	python3 scripts/publish.py --manifest "$(RELEASE_DIR)/manifest.json" --blob-base-url "$(RELEASE_BLOB_BASE_URL)" --scope "$(RELEASE_SCOPE)"
release-formula:
	python3 scripts/release.py formula --manifest "$(RELEASE_DIR)/manifest.json" --output ../../Formula/myctx.rb
