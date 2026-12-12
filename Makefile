# Build variables
BINARY_NAME=iperf3_exporter
VERSION=$(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT=$(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS=-s -w -X github.com/prometheus/common/version.Version=${VERSION} -X github.com/prometheus/common/version.Branch=$(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo "unknown") -X github.com/prometheus/common/version.Revision=${COMMIT} -X github.com/prometheus/common/version.BuildDate=${DATE} -X github.com/prometheus/common/version.BuildUser=makefile
IMAGE ?= ghcr.io/edgard/iperf3_exporter
ARCH ?= $(shell go env GOARCH)

.PHONY: all default build clean test lint vet mod generate docker help

default: all

all: mod generate lint vet test build

help:
	@echo "Available commands:"
	@echo "  all               - Run mod, generate, lint, vet, tests and build the binary (default)"
	@echo "  build             - Build the binary"
	@echo "  clean             - Remove build artifacts"
	@echo "  test              - Run tests"
	@echo "  lint              - Run golangci-lint"
	@echo "  vet               - Run go vet"
	@echo "  mod               - Run go mod tidy and download"
	@echo "  generate          - Run go generate"
	@echo "  docker            - Build Docker image for local development"

build:
	CGO_ENABLED=0 go build -ldflags "${LDFLAGS}" -o ${BINARY_NAME} ./cmd/iperf3_exporter

clean:
	rm -f ${BINARY_NAME}
	rm -rf dist/

test:
	go test ./...

lint:
	golangci-lint run

vet:
	go vet ./...

mod:
	go mod tidy
	go mod download

generate:
	go generate ./...

docker:
	@set -eu; \
	work=$(mktemp -d); trap 'rm -rf "$work"' EXIT; \
	mkdir -p "$work/linux/$(ARCH)"; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath -mod=readonly \
	  -ldflags "$(LDFLAGS)" -o "$work/linux/$(ARCH)/$(BINARY_NAME)" ./cmd/iperf3_exporter; \
	cp Dockerfile "$work"; \
	docker buildx build --platform linux/$(ARCH) --load --build-arg VERSION="$(VERSION)" \
	  -t "$(IMAGE):$(VERSION)" "$work"
