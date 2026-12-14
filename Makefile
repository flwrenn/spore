GO ?= go

.PHONY: build check demo lifecycle

build:
	$(GO) build -trimpath -o bin/spore ./cmd/spore

check:
	$(GO) vet ./...
	$(GO) test -count=1 ./...
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }

demo: build
	./bin/spore plan
	./bin/spore simulate examples/pilot.events

lifecycle: build
	./bin/spore simulate -lifecycle examples/worker.events
