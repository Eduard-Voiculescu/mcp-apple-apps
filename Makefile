BIN ?= bin
PREFIX ?= $(HOME)/bin

HELPER_DIR := internal/eventkit/helper
HELPER_SOURCES := $(wildcard $(HELPER_DIR)/*.swift)
HELPER := $(BIN)/mcp-apple-helper
SERVER := $(BIN)/mcp-apple

.PHONY: all build test test-integration install uninstall clean fmt

all: build

build: $(HELPER) $(SERVER)

# The usage description lives in __TEXT,__info_plist because a command-line tool
# has no bundle to declare it in, and EventKit refuses to ask for consent
# without one.
$(HELPER): $(HELPER_SOURCES) $(HELPER_DIR)/Info.plist
	@mkdir -p $(BIN)
	swiftc -O -o $@ $(HELPER_SOURCES) \
		-Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist \
		-Xlinker $(HELPER_DIR)/Info.plist

$(SERVER): $(shell find . -name '*.go' -not -name '*_test.go') go.mod
	@mkdir -p $(BIN)
	go build -o $@ ./cmd/mcp-apple

test:
	go test ./...

test-integration: build
	MCP_APPLE_HELPER=$(CURDIR)/$(HELPER) go test -tags integration -timeout 300s ./...

# macOS ties consent to a binary's path, so the helper must be installed rather
# than run from a temporary copy: a new path means a new permission prompt.
install: build
	install -d $(PREFIX)
	install -m 0755 $(SERVER) $(HELPER) $(PREFIX)
	@echo "installed $(notdir $(SERVER)) and $(notdir $(HELPER)) to $(PREFIX)"

uninstall:
	rm -f $(PREFIX)/$(notdir $(SERVER)) $(PREFIX)/$(notdir $(HELPER))

fmt:
	gofmt -w .

clean:
	rm -rf $(BIN)
