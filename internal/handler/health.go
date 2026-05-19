package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
)

// Pinger is a monitoring interface
// defined at the consumer layer, not at the implementation layer
type Pinger interface {
	Ping(ctx context.Context) error
}

// The contract for the `/health` endpoint
type ServicesResponse struct {
	Status   string            `json:"status"`
	Services map[string]string `json:"services"`
}

// namedPinger wrapps a Pinger with a name for health monitoring.
// Unexported to control construction via NewNamedPinger
type namedPinger struct {
	name   string
	pinger Pinger
}

func NewNamedPinger(name string, pinger Pinger) *namedPinger {
	return &namedPinger{name: name, pinger: pinger}
}

// HealthHandler takes the services for monitoring.
// and send the status of each of them via HTTP
type HealthHandler struct {
	p []*namedPinger
}

func NewHealthHandler(pingers ...*namedPinger) *HealthHandler {
	return &HealthHandler{p: pingers}
}

// Check knows about HTTP - it does not know what the service implementation is
func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	ctx := r.Context()

	allOk, services := h.checkAll(ctx)

	response := ServicesResponse{
		Status:   "ok",
		Services: services,
	}

	if !allOk {
		response.Status = "degraded"
		w.WriteHeader(http.StatusServiceUnavailable)
	} else {
		w.WriteHeader(http.StatusOK)
	}

	json.NewEncoder(w).Encode(response)
}

// checkAll handles the Ping verification for every services
// build the `services` property and what the general Status is
func (h *HealthHandler) checkAll(ctx context.Context) (bool, map[string]string) {

	services := make(map[string]string)
	allOk := true

	for _, p := range h.p {
		err := p.pinger.Ping(ctx)
		if err != nil {
			// catching and logging the error from the service
			slog.Error("A service is not answering", slog.String("error", err.Error()))
			services[p.name] = "error"
			allOk = false
			continue
		}
		services[p.name] = "ok"
	}
	return allOk, services
}
