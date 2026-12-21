package api_test

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestHealthIsReadyWhileTheEngineTicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()
		time.Sleep(time.Second)
		synctest.Wait()

		rec := send(h, "GET", "/health", "")

		assertStatus(t, rec, http.StatusOK)
		assertJSONBody(t, rec, `{
			"status": "ready", "last_tick_age_ms": 0,
			"ticks": 20, "commands_accepted": 0, "commands_rejected": 0
		}`)
	})
}

func TestHealthReportsAStalledSimulation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := newAPI(t) // never runs, so it never ticks

		time.Sleep(time.Second - time.Millisecond)
		assertStatus(t, send(h, "GET", "/health", ""), http.StatusOK)

		time.Sleep(time.Millisecond)
		rec := send(h, "GET", "/health", "")
		assertStatus(t, rec, http.StatusServiceUnavailable)
		assertJSONBody(t, rec, `{
			"status": "stalled", "last_tick_age_ms": 1000,
			"ticks": 0, "commands_accepted": 0, "commands_rejected": 0
		}`)
	})
}

func TestHealthReportsShuttingDownWhileEverythingElseKeepsWorking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		h.BeginShutdown()

		rec := send(h, "GET", "/health", "")
		assertStatus(t, rec, http.StatusServiceUnavailable)
		var health map[string]any
		decodeBody(t, rec, &health)
		if health["status"] != "shutting_down" {
			t.Errorf("status = %v, want shutting_down", health["status"])
		}
		assertStatus(t, send(h, "GET", "/state", ""), http.StatusOK)
		assertStatus(t, send(h, "POST", "/command/goto", `{"lat": 1, "lon": 2, "alt": 3}`), http.StatusAccepted)
	})
}

func TestHealthCountsAcceptedAndRejectedCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)

		send(h, "POST", "/command/goto", `{"lat": 1, "lon": 2, "alt": 3}`)                        // accepted
		send(h, "POST", "/command/trajectory", `{"waypoints": [{"lat": 1, "lon": 2, "alt": 3}]}`) // accepted
		send(h, "POST", "/command/goto", `{"lat": 100, "lon": 2, "alt": 3}`)                      // 400
		send(h, "POST", "/command/trajectory", `{`)                                               // 400
		send(h, "GET", "/command/goto", "")                                                       // 405: not a command
		send(h, "GET", "/nowhere", "")                                                            // 404: not a command
		stop()
		send(h, "POST", "/command/goto", `{"lat": 1, "lon": 2, "alt": 3}`) // 503 unavailable

		var health map[string]any
		decodeBody(t, send(h, "GET", "/health", ""), &health)
		if health["commands_accepted"] != 2.0 || health["commands_rejected"] != 3.0 {
			t.Errorf("accepted %v, rejected %v; want 2 and 3", health["commands_accepted"], health["commands_rejected"])
		}
	})
}
