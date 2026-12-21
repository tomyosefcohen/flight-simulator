package api

import (
	"net/http"
	"time"
)

// StallThreshold is how old the last tick may be before /health reports the
// simulation as stalled: ten ticks even at the slowest tick rate.
const StallThreshold = time.Second

type healthResponse struct {
	Status           string `json:"status"` // "ready", "stalled" or "shutting_down"
	LastTickAgeMs    int64  `json:"last_tick_age_ms"`
	Ticks            uint64 `json:"ticks"`
	CommandsAccepted uint64 `json:"commands_accepted"`
	CommandsRejected uint64 `json:"commands_rejected"`
}

// BeginShutdown makes /health report "shutting_down" from now on, while every
// other endpoint keeps working.
func (h *Handler) BeginShutdown() {
	h.shuttingDown.Store(true)
}

func (h *Handler) getHealth(w http.ResponseWriter, r *http.Request) {
	snap := h.engine.Latest()
	tickAge := time.Since(snap.LastTick)

	resp := healthResponse{
		Status:           "ready",
		LastTickAgeMs:    tickAge.Milliseconds(),
		Ticks:            snap.Ticks,
		CommandsAccepted: snap.CommandsAccepted,
		CommandsRejected: h.commandsRejected.Load(),
	}
	switch {
	case h.shuttingDown.Load():
		resp.Status = "shutting_down"
	case tickAge >= StallThreshold:
		resp.Status = "stalled"
	}

	status := http.StatusOK
	if resp.Status != "ready" {
		status = http.StatusServiceUnavailable
	}
	h.writeJSON(w, status, resp)
}
