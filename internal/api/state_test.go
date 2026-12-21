package api_test

import (
	"math"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestStateBeforeAnyCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		rec := send(h, "GET", "/state", "")

		assertStatus(t, rec, http.StatusOK)
		assertJSONBody(t, rec, `{
			"lat": 32, "lon": 34.9, "alt": 1000,
			"ground_speed": 0, "vertical_speed": 0, "heading": 0,
			"timestamp": `+mustJSON(t, time.Now().UTC())+`,
			"command": null
		}`)
	})
}

func TestStateShowsAGoToFromAcceptanceToCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		// About 1 km due north at 100 m/s: 10 seconds.
		assertStatus(t, send(h, "POST", "/command/goto", `{"lat": 32.009, "lon": 34.9, "alt": 1000}`), http.StatusAccepted)

		// Read your own write: the state shows the command as soon as it is accepted.
		target := `"target": {"lat": 32.009, "lon": 34.9, "alt": 1000, "speed": 100}`
		assertJSONBody(t, send(h, "GET", "/state", ""), `{
			"lat": 32, "lon": 34.9, "alt": 1000,
			"ground_speed": 0, "vertical_speed": 0, "heading": 0,
			"timestamp": `+mustJSON(t, time.Now().UTC())+`,
			"command": {"id": 1, "type": "goto", "status": "active", `+target+`}
		}`)

		time.Sleep(11 * time.Second)
		synctest.Wait()

		var state map[string]any
		decodeBody(t, send(h, "GET", "/state", ""), &state)
		// Due north is 0 degrees, but rounding may report it just below 360.
		if heading := state["heading"].(float64); math.Min(heading, 360-heading) > 1e-6 {
			t.Errorf("heading = %v, want due north", heading)
		}
		delete(state, "heading")
		assertJSONValue(t, state, `{
			"lat": 32.009, "lon": 34.9, "alt": 1000,
			"ground_speed": 0, "vertical_speed": 0,
			"timestamp": `+mustJSON(t, time.Now().UTC())+`,
			"command": {"id": 1, "type": "goto", "status": "completed", `+target+`}
		}`)
	})
}

func TestStateShowsTrajectoryProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		assertStatus(t, send(h, "POST", "/command/trajectory", `{"waypoints": [
			{"lat": 32.0009, "lon": 34.9, "alt": 1000},
			{"lat": 32.0018, "lon": 34.9, "alt": 1000, "speed": 200}
		]}`), http.StatusAccepted)
		// The first leg (about 100 m at 100 m/s) ends after about 1.05 s and the
		// second (about 100 m at 200 m/s) after about 1.55 s.
		time.Sleep(1200 * time.Millisecond)
		synctest.Wait()

		var state struct {
			Command map[string]any `json:"command"`
		}
		decodeBody(t, send(h, "GET", "/state", ""), &state)
		assertJSONValue(t, state.Command, `{
			"id": 1, "type": "trajectory", "status": "active",
			"target": {"lat": 32.0018, "lon": 34.9, "alt": 1000, "speed": 200},
			"waypoint_index": 1, "waypoint_count": 2, "loop": false
		}`)
	})
}

func TestStateAnswersOnlyGetAndHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, stop := startAPI(t)
		defer stop()

		if rec := send(h, "HEAD", "/state", ""); rec.Code != http.StatusOK {
			t.Errorf("HEAD /state: status %d, want 200", rec.Code)
		}
		rec := send(h, "POST", "/state", "")
		assertError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed", "use GET for /state")
		if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
			t.Errorf("Allow = %q, want GET, HEAD", allow)
		}
	})
}
