GO ?= go

.PHONY: build check verify demo lifecycle

build:
	$(GO) build -trimpath -o bin/spore ./cmd/spore

check:
	$(GO) vet ./...
	$(GO) test -count=1 ./...
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }

verify:
	$(MAKE) check
	$(GO) test -race -count=1 ./...
	$(MAKE) demo lifecycle

demo: build
	./bin/spore plan
	./bin/spore simulate examples/pilot.events

lifecycle: build
	./bin/spore simulate -lifecycle examples/worker.events
