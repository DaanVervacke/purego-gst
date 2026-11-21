# Everything is cgo-free on purpose: the library is opened at run time.
export CGO_ENABLED := 0

GO ?= go

.PHONY: all build test vet fmt lint check clean

all: check

build:
	$(GO) build ./...

# The tests skip when libgstreamer is missing; install gstreamer1 and the
# plugins listed in the README to run them for real.
test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

lint:
	golangci-lint run ./...

check: build vet test lint

clean:
	$(GO) clean ./...
