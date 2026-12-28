export VERSION = $(shell sed -n 's/^  "version": "\(.*\)",$$/\1/p' mygo.json)
PREFIX ?= $(HOME)/.local
NFPM = go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package --config packaging/linux/nfpm.yaml --packager

.PHONY: build install uninstall packages macos lint test

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o dist/ncm .
	go tool mygo build

# Adds NCM to the current user's app menu.
install: build
	install -Dm755 dist/ncm $(PREFIX)/bin/ncm
	sh dist/linux-$$(go env GOARCH)/install.sh

uninstall:
	rm -f $(PREFIX)/bin/ncm
	sh dist/linux-$$(go env GOARCH)/install.sh --uninstall

# Builds dist/packages for Debian, Fedora and Arch Linux, on 64-bit Intel and AMD computers.
packages: build
	rm -rf dist/packages
	mkdir -p dist/packages
	$(NFPM) deb --target dist/packages/ncm-linux-amd64.deb
	$(NFPM) rpm --target dist/packages/ncm-linux-amd64.rpm
	$(NFPM) archlinux --target dist/packages/ncm-linux-amd64.pkg.tar.zst

# Builds dist/NCM-macos.zip for Apple silicon and Intel, without an Apple certificate. On Linux it
# needs rcodesign from https://github.com/indygreg/apple-platform-rs on PATH.
macos:
	rm -f dist/NCM-macos.zip
	go tool mygo build -platform darwin/universal -skip-dmg
	cd dist/darwin-universal && zip -qry ../NCM-macos.zip NCM.app

# Needs golangci-lint 2 from https://golangci-lint.run, and Node.js for the page.
lint:
	golangci-lint fmt --diff ./...
	golangci-lint run ./...
	GOOS=darwin CGO_ENABLED=0 golangci-lint run ./...
	npx --yes prettier@3 --check internal/app/web internal/focus/extension

test:
	go vet ./...
	GOOS=darwin CGO_ENABLED=0 go vet ./...
	go test -race ./...
