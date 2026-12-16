PREFIX ?= $(HOME)/.local

.PHONY: build lint test install uninstall

build:
	go build -o bin/veto ./cmd/veto

lint:
	go run ./internal/tools/commentlint

test: lint
	go vet ./...
	go test -count=1 ./...
	sh scripts/verify-install.sh
	node --test npm/package.test.mjs

install: build
	install -d $(PREFIX)/bin
	install -m 755 bin/veto $(PREFIX)/bin/

uninstall:
	rm -f $(PREFIX)/bin/veto
