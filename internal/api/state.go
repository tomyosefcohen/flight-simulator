package api

import (
	"net/http"
	"time"

	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

// stateResponse is the body of GET /state. Units: degrees, meters above mean
// sea level, meters per second, and degrees true for heading.
type stateResponse struct {
	Lat           float64          `json:"lat"`
	Lon           float64          `json:"lon"`
	Alt           float64          `json:"alt"`
	GroundSpeed   float64          `json:"ground_speed"`
	VerticalSpeed float64          `json:"vertical_speed"`
	Heading       float64          `json:"heading"`
	Timestamp     time.Time        `json:"timestamp"`
	Command       *commandResponse `json:"command"` // null before the first command
}

// commandResponse describes the most recently accepted command.
type commandResponse struct {
	ID     uint64         `json:"id"`
	Type   string         `json:"type"`
	Status string         `json:"status"` // "active" or "completed"
	Target targetResponse `json:"target"`

	// Trajectories only.
	WaypointIndex *int  `json:"waypoint_index,omitempty"`
	WaypointCount *int  `json:"waypoint_count,omitempty"`
	Loop          *bool `json:"loop,omitempty"`
}

type targetResponse struct {
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Alt   float64 `json:"alt"`
	Speed float64 `json:"speed"`
}

func (h *Handler) getState(w http.ResponseWriter, r *http.Request) {
	h.writeJSON(w, http.StatusOK, newStateResponse(h.engine.Latest()))
}

func newStateResponse(snap engine.Snapshot) stateResponse {
	a := snap.Aircraft
	return stateResponse{
		Lat:           a.Position.Lat,
		Lon:           a.Position.Lon,
		Alt:           a.Position.Alt,
		GroundSpeed:   a.GroundSpeed,
		VerticalSpeed: a.VerticalSpeed,
		Heading:       a.Heading,
		Timestamp:     snap.Timestamp.UTC(),
		Command:       newCommandResponse(snap.Command),
	}
}

func newCommandResponse(status *engine.CommandStatus) *commandResponse {
	if status == nil {
		return nil
	}
	p := status.Progress
	resp := &commandResponse{
		ID:     status.ID,
		Type:   string(p.Kind),
		Status: "active",
		Target: targetResponse{
			Lat:   p.Target.Position.Lat,
			Lon:   p.Target.Position.Lon,
			Alt:   p.Target.Position.Alt,
			Speed: p.Target.Speed,
		},
	}
	if p.Completed {
		resp.Status = "completed"
	}
	if p.Kind == flight.Trajectory {
		resp.WaypointIndex = &p.WaypointIndex
		resp.WaypointCount = &p.WaypointCount
		resp.Loop = &p.Loop
	}
	return resp
}
