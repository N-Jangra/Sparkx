BIN      := sparkx
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -ldflags "-X github.com/estra/sparkx/internal/server.Version=$(VERSION)"
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

.PHONY: build run test clean cross lint

build:
	go build $(LDFLAGS) -o $(BIN) ./cmd/sparkx

run: build
	./$(BIN)

test:
	go test -race -count=1 ./...

clean:
	rm -f $(BIN) $(BIN)-*

lint:
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed, skipping"

cross:
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d/ -f1); \
		arch=$$(echo $$platform | cut -d/ -f2); \
		output=$(BIN)-$$os-$$arch; \
		if [ "$$os" = "windows" ]; then output=$$output.exe; fi; \
		echo "Building $$output..."; \
		GOOS=$$os GOARCH=$$arch go build $(LDFLAGS) -o $$output ./cmd/sparkx; \
	done

package: build
	@command -v nfpm >/dev/null 2>&1 || (echo "nfpm not installed: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest" && exit 1)
	nfpm package --packager deb --target $(BIN).deb
	nfpm package --packager rpm --target $(BIN).rpm
