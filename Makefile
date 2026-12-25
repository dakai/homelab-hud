SHELL := /usr/bin/env bash
VERSION ?= 0.2.0-m2

.PHONY: build web vet test check run clean

build: web
	mkdir -p bin
	go build -trimpath -ldflags "-s -w -X homelab-hud/internal/version.Version=$(VERSION)" -o bin/homelab-agent ./cmd/homelab-agent

web:
	cd web && npm run build

vet:
	go vet ./...

test:
	go test ./...

check:
	./scripts/check.sh

run: build
	./bin/homelab-agent -config ./site.json -static ./web/dist

clean:
	rm -rf bin web/dist
