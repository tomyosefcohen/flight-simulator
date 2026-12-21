package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

// This test runs the whole service on a real port and in real time, so it
// waits by polling for each expected state, with a deadline, never by
// sleeping for a guessed duration.
func TestRunServesCommandsThenShutsDownInOrder(t *testing.T) {
	goroutinesBefore := runtime.NumGoroutine()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + listener.Addr().String()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := config{tickRate: 60, drain: time.Second, logLevel: slog.LevelInfo}
	finished := make(chan error, 1)
	go func() { finished <- run(ctx, listener, cfg, slog.New(slog.DiscardHandler)) }()

	waitFor(t, "ready", func() bool {
		status, _ := get(client, base+"/health")
		return status == http.StatusOK
	})

	// About 300 m north and 20 m up at 300 m/s: done in about one second.
	resp, err := client.Post(base+"/command/goto", "application/json",
		strings.NewReader(`{"lat": 32.0027, "lon": 34.9, "alt": 1020, "speed": 300}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("goto: status %d, want 202", resp.StatusCode)
	}
	waitFor(t, "command completed", func() bool {
		_, body := get(client, base+"/state")
		var state struct {
			Lat, Alt float64
			Command  struct{ Status string }
		}
		return json.Unmarshal(body, &state) == nil &&
			state.Command.Status == "completed" && state.Lat == 32.0027 && state.Alt == 1020
	})

	cancel() // as a SIGINT or SIGTERM would

	waitFor(t, "/health reporting shutting_down", func() bool {
		status, body := get(client, base+"/health")
		return status == http.StatusServiceUnavailable && strings.Contains(string(body), `"shutting_down"`)
	})
	if status, _ := get(client, base+"/state"); status != http.StatusOK {
		t.Errorf("during the drain, /state answered %d, want 200", status)
	}

	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("run returned %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return after shutdown")
	}
	if _, err := client.Get(base + "/health"); err == nil {
		t.Error("the server still accepted connections after run returned")
	}

	client.CloseIdleConnections()
	waitFor(t, "every goroutine started by run to exit", func() bool {
		return runtime.NumGoroutine() <= goroutinesBefore
	})
}

// get returns the status and body of a GET request, or zeros if it failed.
func get(client *http.Client, url string) (int, []byte) {
	resp, err := client.Get(url)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	var body json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, body
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
