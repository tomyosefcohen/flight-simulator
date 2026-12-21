package api_test

import (
	"net/http"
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

func TestStopAndHoldRejectWrongMethods(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		for path := range haltPaths {
			rec := send(h, "GET", path, "")
			assertError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed", "use POST for "+path)
			if allow := rec.Header().Get("Allow"); allow != "POST" {
				t.Errorf("%s: Allow = %q, want POST", path, allow)
			}
		}
	})
}

func TestTrajectoryRejectsAnEmptyBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		assertError(t, send(h, "POST", "/command/trajectory", ""), http.StatusBadRequest, "bad_request", "body: must not be empty")
	})
}
