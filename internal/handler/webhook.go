package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/contract"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/gateway"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/idempotency"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/queue"
)

type WebhookHandler struct {
	validator *gateway.Validator
	checker   idempotency.Checker
	queue     queue.Queue
}

func NewWebhookHandler(
	validator *gateway.Validator,
	checker idempotency.Checker,
	queue queue.Queue,
) *WebhookHandler {
	return &WebhookHandler{
		validator: validator,
		checker:   checker,
		queue:     queue,
	}
}

func (h *WebhookHandler) HandleTelegram(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// 1. Validate HTTP method
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		writeError(w, "method not allowed")
		return
	}

	// 2. Validate Telegram-specific concerns (token, body, update_id)
	telegramReq, err := h.validator.Validate(r)
	if err != nil {
		switch {
		case isAuthError(err):
			slog.Warn("rejected unauthenticated request",
				slog.String("error", err.Error()),
			)
			w.WriteHeader(http.StatusUnauthorized)
			writeError(w, "unauthorized")
		default:
			slog.Error("failed to validate telegram request",
				slog.String("error", err.Error()),
			)
			// Return 200 OK on malformed payloads — prevents Telegram
			// from retrying a request that will never succeed.
			respondOK(w)
		}
		return
	}

	// 3. Idempotency check
	idempotencyKey := fmt.Sprintf("%d", telegramReq.UpdateID)
	duplicate, err := h.checker.IsDuplicate(r.Context(), idempotencyKey)
	if err != nil {
		slog.Error("idempotency check failed",
			slog.String("error", err.Error()),
			slog.String("idempotency_key", idempotencyKey),
		)
		// Redis is down — return 200 OK to prevent Telegram retry storm.
		// Message is lost. Acceptable: same tradeoff as original Django webhook.
		// See /docs/decision/003-idempotency-at-gateway
		respondOK(w)
		return
	}
	if duplicate {
		slog.Info("duplicate update discarded",
			slog.String("idempotency_key", idempotencyKey),
		)
		respondOK(w)
		return
	}

	// 4. Build envelope
	envelope := contract.Envelope{
		Source:         contract.SourceTelegram,
		IdempotencyKey: idempotencyKey,
		ReceivedAt:     time.Now().UTC().Format(time.RFC3339),
		Payload:        telegramReq.RawBody,
	}

	envelopeJSON, err := json.Marshal(envelope)
	if err != nil {
		slog.Error("failed to marshal envelope",
			slog.String("error", err.Error()),
		)
		respondOK(w)
		return
	}

	// 5. Enqueue
	if err := h.queue.Publish(r.Context(), envelopeJSON); err != nil {
		slog.Error("failed to enqueue envelope",
			slog.String("error", err.Error()),
			slog.String("idempotency_key", idempotencyKey),
		)
		// Redis publish failed — return 200 OK.
		// Same fault-tolerance rationale as idempotency failure above.
		respondOK(w)
		return
	}

	slog.Info("telegram update enqueued",
		slog.String("idempotency_key", idempotencyKey),
		slog.String("source", string(contract.SourceTelegram)),
	)
	respondOK(w)
}

// isAuthError returns true for errors that indicate a missing or invalid token.
// These are the only errors that warrant a non-200 response to Telegram.
func isAuthError(err error) bool {
	return errors.Is(err, gateway.ErrInvalidToken) || errors.Is(err, gateway.ErrMissingToken)
}

func respondOK(w http.ResponseWriter) {
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func writeError(w http.ResponseWriter, msg string) {
	json.NewEncoder(w).Encode(map[string]string{"status": "error", "message": msg})
}
