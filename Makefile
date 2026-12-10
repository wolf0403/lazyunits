BINARY := lazyunits
GO     ?= go

.PHONY: all build test vet fmt fmt-check clean run

all: build

## build: compile the binary
build:
	$(GO) build -o $(BINARY) .

## test: run unit tests
test:
	$(GO) test ./...

## vet: run go vet
vet:
	$(GO) vet ./...

## fmt: format all Go files
fmt:
	gofmt -w .

## fmt-check: fail if any file is unformatted
fmt-check:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then echo "unformatted files:"; echo "$$out"; exit 1; fi

## run: build and run the TUI
run: build
	./$(BINARY)

## clean: remove build artifacts
clean:
	rm -f $(BINARY)