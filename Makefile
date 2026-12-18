BINARY := leadforge
PREFIX ?= /usr/local
DESTDIR ?=
LDFLAGS := -s -w

.PHONY: build test vet fmt check install uninstall clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) .

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...

install: build
	install -d "$(DESTDIR)$(PREFIX)/bin"
	install -m 0755 $(BINARY) "$(DESTDIR)$(PREFIX)/bin/$(BINARY)"

uninstall:
	rm -f "$(DESTDIR)$(PREFIX)/bin/$(BINARY)"

clean:
	rm -f $(BINARY) $(BINARY).exe
