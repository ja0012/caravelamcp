GO      ?= go
PREFIX  ?= /usr/local
DESTDIR ?=
bindir  := $(DESTDIR)$(PREFIX)/bin
man1dir := $(DESTDIR)$(PREFIX)/share/man/man1
man5dir := $(DESTDIR)$(PREFIX)/share/man/man5
man7dir := $(DESTDIR)$(PREFIX)/share/man/man7
docdir  := $(DESTDIR)$(PREFIX)/share/doc/caravelamcp

BINARIES  := caravelamcp caravelamcp-authenticate mapsmcp drivemcp mailmcp \
             caravelamcp-smoketest
MAN1PAGES := internal/docs/caravelamcp.1 internal/docs/caravelamcp-authenticate.1 \
             internal/docs/mapsmcp.1 internal/docs/drivemcp.1 internal/docs/mailmcp.1 \
             internal/docs/caravelamcp-smoketest.1
MAN5PAGES := internal/docs/caravelamcp.conf.5
MAN7PAGES := internal/docs/caravelamcp.7
MANPAGES  := $(MAN1PAGES) $(MAN5PAGES) $(MAN7PAGES)

.PHONY: all build install uninstall man lint clean test smoketest cli-smoketest vet fmt

all: build

# The smoketest binary is installed as caravelamcp-smoketest (matching its
# manual page) though its package directory is cmd/smoketest.
build:
	$(GO) build -o bin/caravelamcp              ./cmd/server
	$(GO) build -o bin/caravelamcp-authenticate ./cmd/authenticate
	$(GO) build -o bin/mapsmcp                   ./cmd/mapsmcp
	$(GO) build -o bin/drivemcp                  ./cmd/drivemcp
	$(GO) build -o bin/mailmcp                   ./cmd/mailmcp
	$(GO) build -o bin/caravelamcp-smoketest    ./cmd/smoketest

install: build
	install -d $(bindir) $(man1dir) $(man5dir) $(man7dir) $(docdir)
	install -m 755 $(addprefix bin/,$(BINARIES)) $(bindir)/
	install -m 644 $(MAN1PAGES) $(man1dir)/
	install -m 644 $(MAN5PAGES) $(man5dir)/
	install -m 644 $(MAN7PAGES) $(man7dir)/
	install -m 644 caravelamcp.conf.example $(docdir)/

uninstall:
	rm -f $(addprefix $(bindir)/,$(BINARIES))
	rm -f $(addprefix $(man1dir)/,$(notdir $(MAN1PAGES)))
	rm -f $(addprefix $(man5dir)/,$(notdir $(MAN5PAGES)))
	rm -f $(addprefix $(man7dir)/,$(notdir $(MAN7PAGES)))
	rm -f $(docdir)/caravelamcp.conf.example

# Every manual page is also embedded in a binary via go:embed
# (internal/docs/docs.go): `<binary> --man`, `--man 5` and `--man 7` work
# with nothing installed. `install` is the packaging convention so man(1)
# finds them without MANPATH tricks.
man:
	mandoc internal/docs/caravelamcp.7 | less

# Check the mdoc source for syntax problems.
lint:
	mandoc -T lint $(MANPAGES)

test:
	$(GO) test ./...

# Exercise every read-only Google and Bing service against the live APIs
# with the real config (no side effects). Not part of `test` — it needs
# network and valid credentials.
smoketest:
	$(GO) run ./cmd/smoketest $(ARGS)

# The same, but through the command-line front end (<binary> --json ...)
# instead of the MCP server. Needs the binaries built.
cli-smoketest: build
	./cli-smoketest.sh

vet:
	$(GO) vet ./...

fmt:
	gofmt -l .

clean:
	rm -rf bin
