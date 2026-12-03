# SIGMA Makefile
# Signaling Interworking Gateway for Multi-generation Applications

.PHONY: all build test clean docker-up docker-down docker-logs fmt vet lint generate help

# Variables
BINARY_NAME := sigma-sgw
BUILD_DIR := ./build
CMD_DIR := ./cmd/sigma-sgw
CONFIG_FILE := ./config.yaml
GO := go
GOFLAGS := -ldflags="-s -w"
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_TIME := $(shell date -u '+%Y-%m-%d_%H:%M:%S')
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Default target
all: build

# Build the binary
build: $(BUILD_DIR)/$(BINARY_NAME)

$(BUILD_DIR)/$(BINARY_NAME):
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) \
		-ldflags "-X main.version=$(VERSION) -X main.buildTime=$(BUILD_TIME) -X main.gitCommit=$(GIT_COMMIT)" \
		-o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

# Build all components
build-all: build build-ussd build-smsc build-hlr build-eir build-mmsc build-5g

build-ussd:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-ussd ./cmd/sigma-ussd

build-smsc:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-smsc ./cmd/sigma-smsc

build-hlr:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-hlr ./cmd/sigma-hlr

build-eir:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-eir ./cmd/sigma-eir

build-mmsc:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-mmsc ./cmd/sigma-mmsc

build-5g:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) -o $(BUILD_DIR)/sigma-5g ./cmd/sigma-5g

# Run the gateway
run: build
	$(BUILD_DIR)/$(BINARY_NAME) -config $(CONFIG_FILE)

# Run with debug logging
run-debug: build
	$(BUILD_DIR)/$(BINARY_NAME) -config $(CONFIG_FILE) -log-level debug

# Test targets
test:
	$(GO) test -v -race -count=1 ./...

test-unit:
	$(GO) test -v -race -count=1 -short ./pkg/...

test-integration:
	$(GO) test -v -race -count=1 -tags=integration ./...

test-coverage:
	$(GO) test -v -race -count=1 -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html

# Code quality
fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

lint:
	golangci-lint run ./...

generate:
	$(GO) generate ./...

# Docker targets
docker-up:
	docker-compose -f deploy/docker-compose.yml up -d

docker-down:
	docker-compose -f deploy/docker-compose.yml down

docker-down-volumes:
	docker-compose -f deploy/docker-compose.yml down -v

docker-logs:
	docker-compose -f deploy/docker-compose.yml logs -f

docker-ps:
	docker-compose -f deploy/docker-compose.yml ps

docker-build:
	docker build -t sigma/sgw:$(VERSION) -f Dockerfile .

# Development targets
dev-up: docker-up
	@echo "Waiting for services to be ready..."
	@sleep 10
	@make run-debug

dev-down: docker-down

# Lab environment
lab-up:
	docker-compose -f deploy/docker-compose.yml up -d osmo-stp nats redis postgres
	@echo "Waiting for lab services..."
	@sleep 15

lab-down:
	docker-compose -f deploy/docker-compose.yml down

# Diameter lab
diameter-lab-up:
	docker-compose -f deploy/docker-compose.yml up -d freediameter
	@echo "Waiting for freeDiameter..."
	@sleep 10

# 5G SBA lab
sba-lab-up:
	docker-compose -f deploy/docker-compose.yml up -d nrf
	@echo "Waiting for NRF..."
	@sleep 10

# Full lab with all components
full-lab-up:
	docker-compose -f deploy/docker-compose.yml up -d
	@echo "Waiting for all services..."
	@sleep 30

# Clean targets
clean:
	rm -rf $(BUILD_DIR)
	rm -f coverage.out coverage.html

clean-docker:
	docker-compose -f deploy/docker-compose.yml down -v --rmi all

# Dependencies
deps:
	$(GO) mod download
	$(GO) mod tidy
	$(GO) mod verify

deps-update:
	$(GO) get -u ./...
	$(GO) mod tidy

# Generate mocks (requires mockgen)
mocks:
	mockgen -source=pkg/sigma-core/sccp/sccp.go -destination=pkg/sigma-core/sccp/mock_sccp.go -package=sccp
	mockgen -source=pkg/sigma-core/tcap/tcap.go -destination=pkg/sigma-core/tcap/mock_tcap.go -package=tcap
	mockgen -source=pkg/sigma-core/diameter/base/base.go -destination=pkg/sigma-core/diameter/base/mock_base.go -package=base

# Install tools
install-tools:
	$(GO) install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	$(GO) install github.com/golang/mock/mockgen@latest
	$(GO) install github.com/bufbuild/buf/cmd/buf@latest

# Protobuf
proto:
	buf generate

proto-lint:
	buf lint

# Documentation
docs:
	godoc -http=:6060

# Help
help:
	@echo "SIGMA - Signaling Interworking Gateway for Multi-generation Applications"
	@echo ""
	@echo "Usage: make <target>"
	@echo ""
	@echo "Build targets:"
	@echo "  build          Build sigma-sgw binary"
	@echo "  build-all      Build all components"
	@echo "  run            Run sigma-sgw with default config"
	@echo "  run-debug      Run with debug logging"
	@echo ""
	@echo "Test targets:"
	@echo "  test           Run all tests"
	@echo "  test-unit      Run unit tests only"
	@echo "  test-integration Run integration tests"
	@echo "  test-coverage  Run tests with coverage report"
	@echo ""
	@echo "Code quality:"
	@echo "  fmt            Format code"
	@echo "  vet            Run go vet"
	@echo "  lint           Run golangci-lint"
	@echo "  generate       Run go generate"
	@echo ""
	@echo "Docker targets:"
	@echo "  docker-up      Start all services"
	@echo "  docker-down    Stop all services"
	@echo "  docker-logs    View service logs"
	@echo "  docker-build   Build Docker image"
	@echo ""
	@echo "Lab environments:"
	@echo "  lab-up         Start SS7 lab (osmo-stp, nats, redis, postgres)"
	@echo "  diameter-lab-up Start Diameter lab (freediameter)"
	@echo "  sba-lab-up     Start 5G SBA lab (NRF)"
	@echo "  full-lab-up    Start all lab components"
	@echo ""
	@echo "Development:"
	@echo "  dev-up         Start lab + run SGW with debug"
	@echo "  dev-down       Stop lab"
	@echo ""
	@echo "Cleanup:"
	@echo "  clean          Remove build artifacts"
	@echo "  clean-docker   Remove Docker containers and volumes"
	@echo ""
	@echo "Dependencies:"
	@echo "  deps           Download and verify dependencies"
	@echo "  deps-update    Update dependencies"