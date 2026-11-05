PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
GO     ?= go

# Static, reproducible binaries: no cgo, no local paths embedded.
BUILD = CGO_ENABLED=0 $(GO) build -trimpath

.PHONY: all build check test lint install uninstall clean srcinfo

all: build

build:
	$(BUILD) -o build/x ./cmd/x
	$(BUILD) -o build/c ./cmd/c

check: lint test

test:
	$(GO) test -count=1 ./...

lint:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then \
		echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	$(GO) vet ./...
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; \
	else echo "staticcheck not installed; skipped"; fi

install: build
	install -d '$(DESTDIR)$(BINDIR)'
	install -m 755 build/x build/c '$(DESTDIR)$(BINDIR)/'

uninstall:
	rm -f '$(DESTDIR)$(BINDIR)/x' '$(DESTDIR)$(BINDIR)/c'

clean:
	rm -rf build

# Regenerate the AUR metadata after editing packaging/aur/PKGBUILD.
srcinfo:
	cd packaging/aur && makepkg --printsrcinfo > .SRCINFO
