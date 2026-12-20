.PHONY: build test race lint fuzz docs demo snapshot clean

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/threeum-cloud/local-ai-doctor/internal/cli.Version=$(VERSION)

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/aidoctor ./cmd/aidoctor

test:
	go test ./...

race:
	go test -race ./...

lint:
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...
	@command -v golangci-lint >/dev/null && golangci-lint run || echo "golangci-lint not installed; skipped"

fuzz:
	go test ./internal/gguf -run '^$$' -fuzz FuzzParse -fuzztime 30s
	go test ./internal/jsonc -run '^$$' -fuzz FuzzToJSON -fuzztime 30s

docs:
	go run ./tools/gendocs

demo:
	go run ./cmd/aidoctor demo

snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist
