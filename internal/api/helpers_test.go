package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"flightsim/internal/api"
	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

// API tests run inside synctest bubbles: the engine's ticks and timeouts use
// virtual time, so waits are instant and deterministic.

const tickRate = 20

var start = flight.Aircraft{Position: flight.Position{Lat: 32, Lon: 34.9, Alt: 1000}}

// newAPI returns a handler over an engine that is not running yet.
func newAPI(t *testing.T) (*api.Handler, *engine.Engine) {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	e, err := engine.New(engine.Config{TickRate: tickRate, Start: start, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	return api.NewHandler(e, logger), e
}

// startAPI returns a handler over a running engine, and a function that stops the engine.
func startAPI(t *testing.T) (h *api.Handler, e *engine.Engine, stop func()) {
	t.Helper()
	h, e = newAPI(t)
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	return h, e, func() {
		cancel()
		<-e.Done()
	}
}

func send(h *api.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func assertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status %d, want %d; body %s", rec.Code, want, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	assertStatus(t, rec, status)
	assertJSONBody(t, rec, mustJSON(t, map[string]any{"error": map[string]any{"code": code, "message": message}}))
}

// assertJSONBody compares the response body with want as JSON values, ignoring layout.
func assertJSONBody(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal(rec.Body.Bytes(), &gotValue); err != nil {
		t.Fatalf("response body is not JSON: %v: %s", err, rec.Body)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("expected body is not JSON: %v: %s", err, want)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("body\n  %s\nwant\n  %s", bytes.TrimSpace(rec.Body.Bytes()), want)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func waypoint(t *testing.T, lat, lon, alt, speed float64) flight.Waypoint {
	t.Helper()
	wp, err := flight.NewWaypoint(lat, lon, alt, speed)
	if err != nil {
		t.Fatal(err)
	}
	return wp
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("response body is not JSON: %v: %s", err, rec.Body)
	}
}

// assertJSONValue compares a decoded JSON value with want, ignoring layout.
func assertJSONValue(t *testing.T, got any, want string) {
	t.Helper()
	var wantValue any
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("expected value is not JSON: %v: %s", err, want)
	}
	if !reflect.DeepEqual(normalizeJSON(t, got), wantValue) {
		t.Errorf("got\n  %s\nwant\n  %s", mustJSON(t, got), want)
	}
}

// normalizeJSON round-trips v through JSON so it compares equal to a value decoded from text.
func normalizeJSON(t *testing.T, v any) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(mustJSON(t, v)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
