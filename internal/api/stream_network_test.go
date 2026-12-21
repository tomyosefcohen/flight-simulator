package api_test

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"flightsim/internal/api"
	"flightsim/internal/engine"
)

// This test needs a real connection, because the server enforces its read and
// write timeouts on the connection itself, so it runs in real time.
func TestStreamOutlivesTheServerReadAndWriteTimeouts(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	e, err := engine.New(engine.Config{TickRate: 60, Start: start, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	engineCtx, stopEngine := context.WithCancel(context.Background())
	go e.Run(engineCtx)
	defer func() {
		stopEngine()
		<-e.Done()
	}()

	server := httptest.NewUnstartedServer(api.NewHandler(e, logger))
	server.Config.ReadTimeout = 200 * time.Millisecond
	server.Config.WriteTimeout = 200 * time.Millisecond
	server.Start()
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// Read events for five times the server's timeouts.
	lines := bufio.NewScanner(resp.Body)
	events := 0
	for until := time.Now().Add(time.Second); time.Now().Before(until); {
		if !lines.Scan() {
			t.Fatalf("stream ended after %d events: %v", events, lines.Err())
		}
		if strings.HasPrefix(lines.Text(), "data: ") {
			events++
		}
	}
	if events < 30 {
		t.Errorf("only %d events in one second at 60 ticks per second", events)
	}
}
