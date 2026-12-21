package api

import (
	"errors"
	"fmt"
	"net/http"

	"flightsim/internal/engine"
	"flightsim/internal/flight"
)

// maxWaypoints bounds the length of a trajectory.
const maxWaypoints = 1000

// waypointRequest is the body of POST /command/goto and one element of a
// trajectory's waypoints. Pointers tell a missing field from an explicit zero.
type waypointRequest struct {
	Lat   *float64 `json:"lat"`
	Lon   *float64 `json:"lon"`
	Alt   *float64 `json:"alt"`
	Speed *float64 `json:"speed"`
}

type trajectoryRequest struct {
	Waypoints []waypointRequest `json:"waypoints"`
	Loop      *bool             `json:"loop"`
}

type commandAccepted struct {
	CommandID uint64 `json:"command_id"`
	Status    string `json:"status"`
}

func (h *Handler) postGoTo(w http.ResponseWriter, r *http.Request) {
	var req waypointRequest
	if err := decodeStrictJSON(w, r, &req); err != nil {
		h.rejectInvalid(w, r, err)
		return
	}
	target, err := req.toWaypoint()
	if err != nil {
		h.rejectInvalid(w, r, err)
		return
	}
	h.submit(w, r, flight.NewGoTo(target))
}

func (h *Handler) postTrajectory(w http.ResponseWriter, r *http.Request) {
	var req trajectoryRequest
	if err := decodeStrictJSON(w, r, &req); err != nil {
		h.rejectInvalid(w, r, err)
		return
	}
	cmd, err := req.toCommand()
	if err != nil {
		h.rejectInvalid(w, r, err)
		return
	}
	h.submit(w, r, cmd)
}

func (h *Handler) postStop(w http.ResponseWriter, r *http.Request) {
	h.postWithoutParameters(w, r, flight.NewStop())
}

// postHold is an alias of postStop: a hold halts the aircraft exactly like a stop.
func (h *Handler) postHold(w http.ResponseWriter, r *http.Request) {
	h.postWithoutParameters(w, r, flight.NewHold())
}

// postWithoutParameters submits a command that takes no parameters. Its body
// may be empty; otherwise it must be a JSON object with no fields.
func (h *Handler) postWithoutParameters(w http.ResponseWriter, r *http.Request, cmd flight.Command) {
	// A pointer, because decoding null into a struct succeeds and changes
	// nothing; null leaves the pointer nil, while {} sets it.
	var noParameters *struct{}
	err := decodeStrictJSON(w, r, &noParameters)
	switch {
	case errors.Is(err, errEmptyBody):
	case err != nil:
		h.rejectInvalid(w, r, err)
		return
	case noParameters == nil:
		h.rejectInvalid(w, r, errors.New("body: must be a JSON object"))
		return
	}
	h.submit(w, r, cmd)
}

func (req waypointRequest) toWaypoint() (flight.Waypoint, error) {
	switch {
	case req.Lat == nil:
		return flight.Waypoint{}, errors.New("lat: required")
	case req.Lon == nil:
		return flight.Waypoint{}, errors.New("lon: required")
	case req.Alt == nil:
		return flight.Waypoint{}, errors.New("alt: required")
	}
	speed := flight.DefaultSpeed
	if req.Speed != nil {
		speed = *req.Speed
	}
	return flight.NewWaypoint(*req.Lat, *req.Lon, *req.Alt, speed)
}

func (req trajectoryRequest) toCommand() (flight.Command, error) {
	if req.Waypoints == nil {
		return flight.Command{}, errors.New("waypoints: required")
	}
	if len(req.Waypoints) > maxWaypoints {
		return flight.Command{}, fmt.Errorf("waypoints: must be at most %d", maxWaypoints)
	}
	route := make([]flight.Waypoint, len(req.Waypoints))
	for i, wr := range req.Waypoints {
		wp, err := wr.toWaypoint()
		if err != nil {
			return flight.Command{}, fmt.Errorf("waypoints[%d].%w", i, err)
		}
		route[i] = wp
	}
	loop := req.Loop != nil && *req.Loop
	return flight.NewTrajectory(route, loop)
}

// rejectInvalid rejects a command whose body could not be decoded or validated.
func (h *Handler) rejectInvalid(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errBodyTooLarge) {
		h.rejectCommand(w, r, http.StatusRequestEntityTooLarge, "body_too_large", err.Error())
		return
	}
	h.rejectCommand(w, r, http.StatusBadRequest, "bad_request", err.Error())
}

// submit hands a valid command to the engine and reports the outcome.
func (h *Handler) submit(w http.ResponseWriter, r *http.Request, cmd flight.Command) {
	id, err := h.engine.Submit(r.Context(), cmd)
	switch {
	case err == nil:
		h.writeJSON(w, http.StatusAccepted, commandAccepted{CommandID: id, Status: "active"})
	case errors.Is(err, engine.ErrBusy):
		w.Header().Set("Retry-After", "1")
		h.rejectCommand(w, r, http.StatusServiceUnavailable, "busy", "the simulator is busy; retry shortly")
	case errors.Is(err, engine.ErrStopped):
		h.rejectCommand(w, r, http.StatusServiceUnavailable, "unavailable", "the simulator has stopped")
	default:
		// The request was cancelled: the client is gone and nobody reads a response.
		h.log.Debug("command request abandoned by client", "path", r.URL.Path, "error", err)
	}
}
