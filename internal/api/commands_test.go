package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"flightsim/internal/flight"
)

func TestPostGoToAcceptsTheCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, e, stop := startAPI(t)
		defer stop()

		rec := send(h, "POST", "/command/goto", `{"lat": 32.1, "lon": 34.8, "alt": 3000, "speed": 150}`)

		assertStatus(t, rec, http.StatusAccepted)
		assertJSONBody(t, rec, `{"command_id": 1, "status": "active"}`)
		want := waypoint(t, 32.1, 34.8, 3000, 150)
		if cmd := e.Latest().Command; cmd == nil || cmd.Progress.Kind != flight.GoTo || cmd.Progress.Target != want {
			t.Errorf("active command = %+v, want a go-to of %+v", cmd, want)
		}
	})
}

func TestPostGoToUsesTheDefaultSpeedWhenNoneIsGiven(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, e, stop := startAPI(t)
		defer stop()

		for _, body := range []string{
			`{"lat": 1, "lon": 2, "alt": 3}`,
			`{"lat": 1, "lon": 2, "alt": 3, "speed": null}`,
		} {
			assertStatus(t, send(h, "POST", "/command/goto", body), http.StatusAccepted)
			if speed := e.Latest().Command.Progress.Target.Speed; speed != flight.DefaultSpeed {
				t.Errorf("%s: speed %v, want the default %v", body, speed, flight.DefaultSpeed)
			}
		}
	})
}

func TestPostGoToAcceptsExplicitZeroPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		rec := send(h, "POST", "/command/goto", `{"lat": 0, "lon": 0, "alt": 0}`)
		assertStatus(t, rec, http.StatusAccepted)
	})
}

func TestPostTrajectoryAcceptsTheCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, e, stop := startAPI(t)
		defer stop()

		rec := send(h, "POST", "/command/trajectory", `{
			"waypoints": [
				{"lat": 32.1, "lon": 34.8, "alt": 3000, "speed": 150},
				{"lat": 32.2, "lon": 34.9, "alt": 2000}
			],
			"loop": true
		}`)

		assertStatus(t, rec, http.StatusAccepted)
		assertJSONBody(t, rec, `{"command_id": 1, "status": "active"}`)
		p := e.Latest().Command.Progress
		if p.Kind != flight.Trajectory || p.WaypointCount != 2 || !p.Loop || p.Target != waypoint(t, 32.1, 34.8, 3000, 150) {
			t.Errorf("progress = %+v, want a looping two-waypoint trajectory", p)
		}
	})
}

func TestPostGoToRejectsInvalidBodies(t *testing.T) {
	tests := []struct {
		name, body, wantMessage string
	}{
		{"empty body", ``, "body: must not be empty"},
		{"malformed JSON", `{"lat": 1,}`, "body: malformed JSON at byte 11"},
		{"truncated JSON", `{"lat": 1`, "body: malformed JSON: unexpected end"},
		{"trailing data", `{"lat": 1, "lon": 2, "alt": 3} {}`, "body: must contain a single JSON value"},
		{"not an object", `[1, 2, 3]`, "body: must be a JSON object"},
		{"unknown field", `{"lat": 1, "lon": 2, "alt": 3, "heading": 90}`, `body: unknown field "heading"`},
		{"wrong type", `{"lat": "north", "lon": 2, "alt": 3}`, "lat: must be a JSON number"},
		{"missing lat", `{"lon": 2, "alt": 3}`, "lat: required"},
		{"null lat", `{"lat": null, "lon": 2, "alt": 3}`, "lat: required"},
		{"missing lon", `{"lat": 1, "alt": 3}`, "lon: required"},
		{"missing alt", `{"lat": 1, "lon": 2}`, "alt: required"},
		{"null body", `null`, "lat: required"},
		{"lat out of range", `{"lat": 91, "lon": 2, "alt": 3}`, "lat: must be between -90 and 90"},
		{"lon out of range", `{"lat": 1, "lon": -181, "alt": 3}`, "lon: must be between -180 and 180"},
		{"alt out of range", `{"lat": 1, "lon": 2, "alt": -1}`, "alt: must be between 0 and 20000"},
		{"zero speed", `{"lat": 1, "lon": 2, "alt": 3, "speed": 0}`, "speed: must be greater than 0 and at most 300"},
		{"speed out of range", `{"lat": 1, "lon": 2, "alt": 3, "speed": 301}`, "speed: must be greater than 0 and at most 300"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, e, stop := startAPI(t)
				defer stop()

				rec := send(h, "POST", "/command/goto", tt.body)

				assertError(t, rec, http.StatusBadRequest, "bad_request", tt.wantMessage)
				if cmd := e.Latest().Command; cmd != nil {
					t.Errorf("rejected request still produced command %+v", cmd)
				}
			})
		})
	}
}

func TestPostTrajectoryRejectsInvalidBodies(t *testing.T) {
	valid := `{"lat": 1, "lon": 2, "alt": 3}`
	tests := []struct {
		name, body, wantMessage string
	}{
		{"missing waypoints", `{"loop": false}`, "waypoints: required"},
		{"null waypoints", `{"waypoints": null}`, "waypoints: required"},
		{"empty waypoints", `{"waypoints": []}`, "waypoints: must not be empty"},
		{"waypoints not an array", `{"waypoints": {}}`, "waypoints: must be a JSON array"},
		{"invalid second waypoint", `{"waypoints": [` + valid + `, {"lat": 95, "lon": 2, "alt": 3}]}`, "waypoints[1].lat: must be between -90 and 90"},
		{"missing field in a waypoint", `{"waypoints": [` + valid + `, {"lat": 1, "alt": 3}]}`, "waypoints[1].lon: required"},
		{"wrong type in a waypoint", `{"waypoints": [` + valid + `, {"lat": 1, "lon": true, "alt": 3}]}`, "waypoints[1].lon: must be a JSON number"},
		{"unknown field in a waypoint", `{"waypoints": [{"lat": 1, "lon": 2, "alt": 3, "x": 0}]}`, `body: unknown field "x"`},
		{"loop not a boolean", `{"waypoints": [` + valid + `], "loop": "yes"}`, "loop: must be a JSON boolean"},
		{"looping one waypoint", `{"waypoints": [` + valid + `], "loop": true}`, "loop: needs at least two distinct waypoints"},
		{"too many waypoints", `{"waypoints": [` + strings.Repeat(valid+",", 1000) + valid + `]}`, "waypoints: must be at most 1000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, stop := startAPI(t)
				defer stop()

				rec := send(h, "POST", "/command/trajectory", tt.body)

				assertError(t, rec, http.StatusBadRequest, "bad_request", tt.wantMessage)
			})
		})
	}
}

func TestTrajectoryRejectsAnEmptyBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		assertError(t, send(h, "POST", "/command/trajectory", ""), http.StatusBadRequest, "bad_request", "body: must not be empty")
	})
}

func TestPostTrajectoryAcceptsTheMaximumNumberOfWaypoints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()
		wp := `{"lat": 1, "lon": 2, "alt": 3}`

		rec := send(h, "POST", "/command/trajectory", `{"waypoints": [`+strings.Repeat(wp+",", 999)+wp+`]}`)

		assertStatus(t, rec, http.StatusAccepted)
	})
}

func TestCommandBodyOverTheSizeLimitIsRejected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()
		padding := strings.Repeat(" ", 256<<10)

		for _, body := range []string{
			`{"lat": 1, "lon": 2, "alt": 3}` + padding, // the value fits; the body does not
			`{"lat": 1,` + padding + `"lon": 2, "alt": 3}`,
		} {
			rec := send(h, "POST", "/command/goto", body)
			assertError(t, rec, http.StatusRequestEntityTooLarge, "body_too_large", "body: must be at most 262144 bytes")
		}
	})
}

func TestCommandIsRejectedAsBusyWhenTheEngineQueueStaysFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := newAPI(t) // the engine is not running, so nothing drains its queue
		ctx, cancel := context.WithCancel(context.Background())
		body := `{"lat": 1, "lon": 2, "alt": 3}`

		var wg sync.WaitGroup
		for range 16 { // fill the queue; these wait for a reply that never comes
			wg.Go(func() {
				req := httptest.NewRequestWithContext(ctx, "POST", "/command/goto", strings.NewReader(body))
				h.ServeHTTP(httptest.NewRecorder(), req)
			})
		}
		synctest.Wait()

		began := time.Now()
		rec := send(h, "POST", "/command/goto", body)

		assertError(t, rec, http.StatusServiceUnavailable, "busy", "the simulator is busy; retry shortly")
		if got := rec.Header().Get("Retry-After"); got != "1" {
			t.Errorf("Retry-After = %q, want 1", got)
		}
		if waited := time.Since(began); waited != time.Second {
			t.Errorf("waited %v before answering, want 1s", waited)
		}

		cancel()
		wg.Wait()
	})
}

func TestCommandIsRejectedAsUnavailableOnceTheEngineHasStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		stop()

		rec := send(h, "POST", "/command/goto", `{"lat": 1, "lon": 2, "alt": 3}`)

		assertError(t, rec, http.StatusServiceUnavailable, "unavailable", "the simulator has stopped")
	})
}

func TestCommandFromAClientThatHasGoneGetsNoResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := newAPI(t) // not running: the command is queued but never accepted
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		req := httptest.NewRequestWithContext(ctx, "POST", "/command/goto", strings.NewReader(`{"lat": 1, "lon": 2, "alt": 3}`))
		rec := httptest.NewRecorder()

		h.ServeHTTP(rec, req)

		if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
			t.Errorf("wrote %d %q to a client that had gone", rec.Code, rec.Body)
		}
	})
}

func TestUnknownPathsAndWrongMethodsGetJSONErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		assertError(t, send(h, "GET", "/nowhere", ""), http.StatusNotFound, "not_found", "no endpoint at /nowhere")
		assertError(t, send(h, "GET", "/command/goto/", ""), http.StatusNotFound, "not_found", "no endpoint at /command/goto/")

		for _, path := range []string{"/command/goto", "/command/trajectory"} {
			rec := send(h, "GET", path, "")
			assertError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed", "use POST for "+path)
			if allow := rec.Header().Get("Allow"); allow != "POST" {
				t.Errorf("%s: Allow = %q, want POST", path, allow)
			}
		}
	})
}
