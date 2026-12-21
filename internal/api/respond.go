package api

import (
	"encoding/json"
	"net/http"
)

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *Handler) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// The status is already sent; the usual cause is a client that went away.
		h.log.Debug("response not fully written", "error", err)
	}
}

func (h *Handler) writeError(w http.ResponseWriter, status int, code, message string) {
	h.writeJSON(w, status, errorResponse{Error: errorDetail{Code: code, Message: message}})
}

// rejectCommand answers a command request with an error and counts it as rejected.
func (h *Handler) rejectCommand(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	h.commandsRejected.Add(1)
	h.log.Warn("command rejected", "path", r.URL.Path, "code", code, "reason", message)
	h.writeError(w, status, code, message)
}
