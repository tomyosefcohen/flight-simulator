package api_test

import (
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// haltPaths are the two endpoints that halt the aircraft; /command/hold is an alias of /command/stop.
var haltPaths = map[string]string{"/command/stop": "stop", "/command/hold": "hold"}

func TestStopAndHoldAcceptAnEmptyOrEmptyObjectBody(t *testing.T) {
	for path := range haltPaths {
		for _, body := range []string{``, `{}`, " { } \n"} {
			synctest.Test(t, func(t *testing.T) {
				h, _, stop := startAPI(t)
				defer stop()

				rec := send(h, "POST", path, body)

				assertStatus(t, rec, http.StatusAccepted)
				assertJSONBody(t, rec, `{"command_id": 1, "status": "active"}`)
			})
		}
	}
}

func TestStopAndHoldHaltTheAircraftWhereItIs(t *testing.T) {
	for path, commandType := range haltPaths {
		t.Run(commandType, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, e, stop := startAPI(t)
				defer stop()
				assertStatus(t, send(h, "POST", "/command/goto", `{"lat": 33, "lon": 35, "alt": 3000}`), http.StatusAccepted)
				time.Sleep(time.Second)
				synctest.Wait()

				assertStatus(t, send(h, "POST", path, ""), http.StatusAccepted)
				halted := e.Latest().Aircraft.Position

				time.Sleep(time.Second / tickRate)
				synctest.Wait()
				var state map[string]any
				decodeBody(t, send(h, "GET", "/state", ""), &state)
				assertJSONValue(t, state["command"], `{
					"id": 2, "type": "`+commandType+`", "status": "completed",
					"target": `+mustJSON(t, map[string]float64{"lat": halted.Lat, "lon": halted.Lon, "alt": halted.Alt, "speed": 0})+`
				}`)
				if state["lat"] != halted.Lat || state["lon"] != halted.Lon || state["alt"] != halted.Alt {
					t.Errorf("position %v, %v, %v; want unchanged at %+v", state["lat"], state["lon"], state["alt"], halted)
				}
				if state["ground_speed"] != 0.0 || state["vertical_speed"] != 0.0 {
					t.Errorf("speeds %v, %v; want 0, 0", state["ground_speed"], state["vertical_speed"])
				}

				time.Sleep(time.Second)
				synctest.Wait()
				if got := e.Latest().Aircraft.Position; got != halted {
					t.Errorf("aircraft moved after halting: %+v, want %+v", got, halted)
				}
			})
		})
	}
}

func TestStopAndHoldRejectInvalidBodies(t *testing.T) {
	tests := []struct {
		name, body, wantMessage string
	}{
		{"a parameter", `{"speed": 1}`, `body: unknown field "speed"`},
		{"malformed JSON", `{`, "body: malformed JSON: unexpected end"},
		{"trailing data", `{} {}`, "body: must contain a single JSON value"},
		{"not an object", `[1]`, "body: must be a JSON object"},
		{"null", `null`, "body: must be a JSON object"},
	}
	for path := range haltPaths {
		for _, tt := range tests {
			t.Run(path+" "+tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, e, stop := startAPI(t)
					defer stop()

					assertError(t, send(h, "POST", path, tt.body), http.StatusBadRequest, "bad_request", tt.wantMessage)
					if cmd := e.Latest().Command; cmd != nil {
						t.Errorf("rejected request still produced command %+v", cmd)
					}
				})
			})
		}
	}
}

func TestStopAndHoldRejectOversizedBodiesAndWrongMethods(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		for path := range haltPaths {
			assertError(t, send(h, "POST", path, `{}`+strings.Repeat(" ", 256<<10)),
				http.StatusRequestEntityTooLarge, "body_too_large", "body: must be at most 262144 bytes")

			rec := send(h, "GET", path, "")
			assertError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed", "use POST for "+path)
			if allow := rec.Header().Get("Allow"); allow != "POST" {
				t.Errorf("%s: Allow = %q, want POST", path, allow)
			}
		}
	})
}

func TestStopAndHoldAreUnavailableOnceTheSimulatorHasStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		stop()

		for path := range haltPaths {
			assertError(t, send(h, "POST", path, ""), http.StatusServiceUnavailable, "unavailable", "the simulator has stopped")
		}
	})
}

func TestStopAndHoldAreCountedLikeOtherCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		send(h, "POST", "/command/stop", "")         // accepted
		send(h, "POST", "/command/hold", `{}`)       // accepted
		send(h, "POST", "/command/stop", `{"x": 1}`) // 400
		send(h, "POST", "/command/hold", `not json`) // 400
		send(h, "GET", "/command/stop", "")          // 405: not a command

		var health map[string]any
		decodeBody(t, send(h, "GET", "/health", ""), &health)
		if health["commands_accepted"] != 2.0 || health["commands_rejected"] != 2.0 {
			t.Errorf("accepted %v, rejected %v; want 2 and 2", health["commands_accepted"], health["commands_rejected"])
		}
	})
}

func TestGoToStillRejectsAnEmptyBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		for _, path := range []string{"/command/goto", "/command/trajectory"} {
			assertError(t, send(h, "POST", path, ""), http.StatusBadRequest, "bad_request", "body: must not be empty")
		}
	})
}
