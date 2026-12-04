PREFIX ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

ptt: *.go go.mod
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ptt .

install: ptt
	install -Dm755 ptt $(PREFIX)/bin/ptt

uninstall:
	rm -f $(PREFIX)/bin/ptt

clean:
	rm -f ptt

.PHONY: install uninstall clean
