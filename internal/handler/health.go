package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/queue"
)

type RedisResponse struct {
	Status string `json:"status"`
	Redis  string `json:"redis"`
}

type HealthHandler struct {
	p queue.Pinger
}

func NewHealthHandler(p queue.Pinger) *HealthHandler {
	return &HealthHandler{p: p}
}

func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// checking queue health
	err := h.p.Ping(r.Context())

	if err != nil {
		slog.Error("Redis is not answering", slog.String("error", err.Error()))

		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(RedisResponse{Status: "error", Redis: "down"})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(RedisResponse{Status: "ok", Redis: "ok"})
}
