package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"flightsim/internal/engine"
)

// streamWriteTimeout bounds each write to a stream. A client that cannot take
// one event within it is disconnected. Each write sets its own deadline, so
// the server's overall WriteTimeout never cuts off a healthy stream.
const streamWriteTimeout = 5 * time.Second

// CloseStreams ends every open stream and refuses new ones. It is meant to run
// as the HTTP server begins shutting down, because the server waits for
// active requests to finish and a stream never finishes on its own.
func (h *Handler) CloseStreams() {
	h.closeStreamsOnce.Do(func() { close(h.streamsClosed) })
}

// getStream sends the aircraft state as Server-Sent Events: one event per
// published snapshot (each tick and each accepted command), each a "data:"
// line holding the same JSON as GET /state.
// A client that reads slowly skips to the latest state; it never slows the
// simulation.
func (h *Handler) getStream(w http.ResponseWriter, r *http.Request) {
	select {
	case <-h.streamsClosed:
		h.writeError(w, http.StatusServiceUnavailable, "unavailable", "the server is shutting down")
		return
	default:
	}

	sub, err := h.engine.Subscribe(r.Context())
	switch {
	case errors.Is(err, engine.ErrTooManySubscribers):
		w.Header().Set("Retry-After", "1")
		h.writeError(w, http.StatusServiceUnavailable, "busy", "too many open streams; retry shortly")
		return
	case errors.Is(err, engine.ErrStopped):
		h.writeError(w, http.StatusServiceUnavailable, "unavailable", "the simulator has stopped")
		return
	case err != nil:
		return // the client is gone
	}
	defer sub.Close()

	h.log.Info("stream opened", "remote", r.RemoteAddr)
	reason := h.sendEvents(w, r, sub)
	h.log.Info("stream closed", "remote", r.RemoteAddr, "reason", reason)
}

// sendEvents writes each snapshot from sub to the client until the stream
// ends, and returns why it ended.
func (h *Handler) sendEvents(w http.ResponseWriter, r *http.Request, sub *engine.Subscription) string {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)

	for {
		select {
		case <-r.Context().Done():
			return "client disconnected"
		case <-h.streamsClosed:
			return "server shutting down"
		case snap, ok := <-sub.Updates():
			if !ok {
				return "simulator stopped"
			}
			if err := writeEvent(w, rc, snap); err != nil {
				return "write failed: " + err.Error()
			}
		}
	}
}

func writeEvent(w http.ResponseWriter, rc *http.ResponseController, snap engine.Snapshot) error {
	data, err := json.Marshal(newStateResponse(snap))
	if err != nil {
		return err
	}
	if err := rc.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
		return err
	}
	return rc.Flush()
}
