.PHONY: test test-race vet conformance build build-desktop run-desktop cross-build clean

BINARY_DIR ?= dist

test:
	CGO_ENABLED=0 go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

conformance:
	CGO_ENABLED=0 go run ./cmd/conformance vectors
	CGO_ENABLED=0 go run ./cmd/conformance e2e

build:
	mkdir -p $(BINARY_DIR)
	CGO_ENABLED=0 go build -o $(BINARY_DIR)/astraia-sync-server ./cmd/sync-server
	CGO_ENABLED=0 go build -o $(BINARY_DIR)/astraia-conformance ./cmd/conformance
	CGO_ENABLED=0 go build -o $(BINARY_DIR)/astraia-desktop ./clients/desktop

build-desktop:
	mkdir -p $(BINARY_DIR)
	CGO_ENABLED=0 go build -o $(BINARY_DIR)/astraia-desktop ./clients/desktop

run-desktop:
	CGO_ENABLED=0 go run ./clients/desktop

cross-build:
	mkdir -p $(BINARY_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(BINARY_DIR)/astraia-sync-server-linux-amd64 ./cmd/sync-server
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o $(BINARY_DIR)/astraia-sync-server-linux-arm64 ./cmd/sync-server
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o $(BINARY_DIR)/astraia-sync-server-darwin-arm64 ./cmd/sync-server
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o $(BINARY_DIR)/astraia-sync-server-windows-amd64.exe ./cmd/sync-server
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o $(BINARY_DIR)/astraia-desktop-linux-amd64 ./clients/desktop
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o $(BINARY_DIR)/astraia-desktop-darwin-arm64 ./clients/desktop
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o $(BINARY_DIR)/astraia-desktop-windows-amd64.exe ./clients/desktop

clean:
	rm -rf $(BINARY_DIR)
