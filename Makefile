GO ?= go

.PHONY: build check demo

build:
	$(GO) build -trimpath -o bin/runnerctl ./cmd/runnerctl

check:
	$(GO) vet ./...
	$(GO) test -count=1 ./...
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }

demo: build
	./bin/runnerctl plan
	./bin/runnerctl simulate examples/pilot.events
