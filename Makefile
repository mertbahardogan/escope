# Makefile for escope project

# Binary name
BINARY_NAME=escope

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOMOD=$(GOCMD) mod


.PHONY: all build clean tidy fmt lint help install run dev release test test-go test-web test-coverage test-go-coverage test-e2e test-commands

# Default target
all: clean build

# Build the application
build:
	@echo "Building $(BINARY_NAME)..."
	$(GOBUILD) -o $(BINARY_NAME) .
	@echo "Build complete: $(BINARY_NAME)"

# Clean build artifacts
clean:
	@echo "Cleaning..."
	$(GOCLEAN)
	rm -f $(BINARY_NAME)
	@echo "Clean complete"

# Install dependencies
tidy:
	@echo "Installing dependencies..."
	$(GOMOD) download
	$(GOMOD) tidy
	@echo "Dependencies installed"

# Format code
fmt:
	@echo "Formatting code..."
	$(GOCMD) fmt ./...
	@echo "Code formatting complete"

# Lint code (requires golangci-lint)
lint:
	@echo "Linting code..."
	golangci-lint run
	@echo "Linting complete"

# Install the application
install: build
	@echo "Installing $(BINARY_NAME)..."
	cp $(BINARY_NAME) /usr/local/bin/
	@echo "Installation complete"

# Run the application
run: build
	@echo "Running $(BINARY_NAME)..."
	./$(BINARY_NAME)

# Development mode - run with hot reload (requires air)
dev:
	@echo "Starting development server..."
	air

# Create release build
release: clean
	@echo "Creating release build..."
	CGO_ENABLED=0 $(GOBUILD) -a -installsuffix cgo -o $(BINARY_NAME) .
	@echo "Release build complete"


test: test-go test-web

test-go:
	$(GOCMD) test ./...

internal/webui/node_modules/.package-lock.json: internal/webui/package.json internal/webui/package-lock.json
	npm --prefix internal/webui ci --ignore-scripts --no-audit --no-fund

test-web: internal/webui/node_modules/.package-lock.json
	@mkdir -p build
	node --test --experimental-test-coverage --test-coverage-include='internal/webui/static/*.js' --test-coverage-lines=80 \
		--test-reporter=spec --test-reporter-destination=stdout \
		--test-reporter=lcov --test-reporter-destination=build/web-coverage.info internal/webui/*_test.mjs

test-coverage: test-go-coverage test-web

test-go-coverage:
	$(GOCMD) test -race -coverpkg=./... -coverprofile=coverage.out ./...
	$(GOCMD) tool cover -func=coverage.out > coverage.txt
	$(GOCMD) tool cover -html=coverage.out -o coverage.html
	@tail -1 coverage.txt
	@awk '$$1 == "total:" {coverage = $$NF + 0} END {if (coverage < 80) {print "Go statement coverage must be at least 80%"; exit 1}}' coverage.txt

test-e2e: build
	python3 -B -m unittest discover -v -s tests/e2e

test-commands: build
	@./$(BINARY_NAME) --help >/dev/null
	@./$(BINARY_NAME) analyze --help >/dev/null
	@./$(BINARY_NAME) calculator --help >/dev/null
	@./$(BINARY_NAME) calculator knn --help >/dev/null
	@./$(BINARY_NAME) check --help >/dev/null
	@./$(BINARY_NAME) cluster --help >/dev/null
	@./$(BINARY_NAME) cluster caches --help >/dev/null
	@./$(BINARY_NAME) cluster hot-threads --help >/dev/null
	@./$(BINARY_NAME) cluster overview --help >/dev/null
	@./$(BINARY_NAME) cluster ping --help >/dev/null
	@./$(BINARY_NAME) config --help >/dev/null
	@./$(BINARY_NAME) config clear --help >/dev/null
	@./$(BINARY_NAME) config current --help >/dev/null
	@./$(BINARY_NAME) config delete --help >/dev/null
	@./$(BINARY_NAME) config get --help >/dev/null
	@./$(BINARY_NAME) config list --help >/dev/null
	@./$(BINARY_NAME) config switch --help >/dev/null
	@./$(BINARY_NAME) config timeout --help >/dev/null
	@./$(BINARY_NAME) hot-threads --help >/dev/null
	@./$(BINARY_NAME) index --help >/dev/null
	@./$(BINARY_NAME) index analyzer --help >/dev/null
	@./$(BINARY_NAME) index cardinality --help >/dev/null
	@./$(BINARY_NAME) index disk-usage --help >/dev/null
	@./$(BINARY_NAME) index exists --help >/dev/null
	@./$(BINARY_NAME) index mapping --help >/dev/null
	@./$(BINARY_NAME) index settings --help >/dev/null
	@./$(BINARY_NAME) index sort --help >/dev/null
	@./$(BINARY_NAME) index system --help >/dev/null
	@./$(BINARY_NAME) index use --help >/dev/null
	@./$(BINARY_NAME) lucene --help >/dev/null
	@./$(BINARY_NAME) node --help >/dev/null
	@./$(BINARY_NAME) node dist --help >/dev/null
	@./$(BINARY_NAME) node gc --help >/dev/null
	@./$(BINARY_NAME) node hot-threads --help >/dev/null
	@./$(BINARY_NAME) node tasks --help >/dev/null
	@./$(BINARY_NAME) record --help >/dev/null
	@./$(BINARY_NAME) record hot-threads --help >/dev/null
	@./$(BINARY_NAME) record jvm --help >/dev/null
	@./$(BINARY_NAME) record log --help >/dev/null
	@./$(BINARY_NAME) record pressure --help >/dev/null
	@./$(BINARY_NAME) record recurring-queries --help >/dev/null
	@./$(BINARY_NAME) record start --help >/dev/null
	@./$(BINARY_NAME) record status --help >/dev/null
	@./$(BINARY_NAME) record stop --help >/dev/null
	@./$(BINARY_NAME) record vector-cache --help >/dev/null
	@./$(BINARY_NAME) segments --help >/dev/null
	@./$(BINARY_NAME) shard --help >/dev/null
	@./$(BINARY_NAME) shard dist --help >/dev/null
	@./$(BINARY_NAME) shard sort --help >/dev/null
	@./$(BINARY_NAME) shard system --help >/dev/null
	@./$(BINARY_NAME) termvectors --help >/dev/null
	@./$(BINARY_NAME) upgrade --help >/dev/null
	@./$(BINARY_NAME) web --help >/dev/null
	@echo "Command help checks passed"

# Show help
help:
	@echo "Available commands:"
	@echo "  build        - Build the application"
	@echo "  clean        - Clean build artifacts"
	@echo "  tidy         - Install dependencies"
	@echo "  fmt          - Format code"
	@echo "  lint         - Lint code (requires golangci-lint)"
	@echo "  install      - Install the application"
	@echo "  run          - Build and run the application"
	@echo "  dev          - Run with hot reload (requires air)"
	@echo "  release      - Create release build"
	@echo "  test         - Run Go and web UI tests"
	@echo "  test-go      - Run Go tests"
	@echo "  test-web     - Test the dashboard and enforce 80% JavaScript line coverage"
	@echo "  test-coverage - Check both coverage thresholds and run Go race checks"
	@echo "  test-go-coverage - Check for races and enforce 80% Go statement coverage"
	@echo "  test-e2e     - Test CLI and Chromium with isolated Elasticsearch clusters"
	@echo "  test-commands - Check CLI help without contacting a cluster"
	@echo "  help         - Show this help message"
