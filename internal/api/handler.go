// Package api serves the simulator's HTTP JSON interface. Handlers never touch
// simulation state: they submit commands to the engine and read its snapshots.
package api

import (
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"

	"flightsim/internal/engine"
)

// Handler routes and serves every endpoint.
type Handler struct {
	engine *engine.Engine
	log    *slog.Logger
	mux    *http.ServeMux

	commandsRejected atomic.Uint64
	shuttingDown     atomic.Bool
	streamsClosed    chan struct{} // closed by CloseStreams
	closeStreamsOnce sync.Once
}

// NewHandler returns a Handler serving the API for e.
func NewHandler(e *engine.Engine, log *slog.Logger) *Handler {
	h := &Handler{engine: e, log: log, mux: http.NewServeMux(), streamsClosed: make(chan struct{})}

	h.route("POST", "/command/goto", h.postGoTo)
	h.route("POST", "/command/trajectory", h.postTrajectory)
	h.route("POST", "/command/stop", h.postStop)
	h.route("POST", "/command/hold", h.postHold)
	h.route("GET", "/state", h.getState)
	h.route("GET", "/health", h.getHealth)
	h.route("GET", "/stream", h.getStream)
	h.mux.HandleFunc("/", h.notFound)
	return h
}

// route registers handle for method and path, and answers any other method on
// path with a JSON 405, rather than the router's plain-text one.
func (h *Handler) route(method, path string, handle http.HandlerFunc) {
	h.mux.HandleFunc(method+" "+path, handle)

	allowed := method
	if method == http.MethodGet {
		allowed = "GET, HEAD" // the router serves HEAD with the GET handler
	}
	h.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allowed)
		h.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use "+method+" for "+path)
	})
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.writeError(w, http.StatusNotFound, "not_found", "no endpoint at "+r.URL.Path)
}
