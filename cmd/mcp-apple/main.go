// Command mcp-apple serves Apple Reminders over MCP, reaching the store through
// a Swift helper that owns this server's EventKit access.
package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/eduardvoiculescu/mcp-apple/internal/eventkit"
	"github.com/eduardvoiculescu/mcp-apple/internal/reminders"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	serverName = "mcp-apple"
	version    = "0.2.0"
)

const (
	timeoutEnvVar = "MCP_APPLE_TIMEOUT"

	// defaultTimeout guards against a wedged helper rather than routine
	// slowness: EventKit operations take milliseconds.
	defaultTimeout = 30 * time.Second
)

func main() {
	// The stdio transport owns stdout, so logging goes to stderr. A stray write
	// to stdout corrupts the JSON-RPC stream.
	logger := log.New(os.Stderr, serverName+": ", log.LstdFlags)

	helper, err := eventkit.Locate()
	if err != nil {
		logger.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: version}, nil)
	reminders.Register(server, reminders.NewService(eventkit.New(helper, helperTimeout(logger)), time.Local))

	// A client shuts this server down by closing stdin or signalling it. Neither
	// is a failure, so neither should look like one in the client's logs.
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		logger.Fatalf("server stopped: %v", err)
	}
}

func helperTimeout(logger *log.Logger) time.Duration {
	raw := os.Getenv(timeoutEnvVar)
	if raw == "" {
		return defaultTimeout
	}

	timeout, err := time.ParseDuration(raw)
	if err != nil {
		logger.Printf("ignoring %s=%q: %v", timeoutEnvVar, raw, err)
		return defaultTimeout
	}
	if timeout <= 0 {
		logger.Printf("ignoring %s=%q: timeout must be positive", timeoutEnvVar, raw)
		return defaultTimeout
	}

	return timeout
}
