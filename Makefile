PREFIX ?= $(HOME)/.local

.PHONY: build install uninstall macos lint test

build:
	CGO_ENABLED=0 go build -trimpath -o dist/ncm .
	go tool mygo build

# Adds NCM to the current user's app menu.
install: build
	install -Dm755 dist/ncm $(PREFIX)/bin/ncm
	sh dist/linux-$$(go env GOARCH)/install.sh

uninstall:
	rm -f $(PREFIX)/bin/ncm
	sh dist/linux-$$(go env GOARCH)/install.sh --uninstall

# Builds dist/NCM-macos.zip for Apple silicon and Intel, on Linux or macOS. It needs rcodesign from
# https://github.com/indygreg/apple-platform-rs on PATH and signs without an Apple certificate.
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
