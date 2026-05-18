package contract

import "encoding/json"

// Source identifies the messaging platform that originated the request
// (this give us a future-feature-placeholder to add WhatsApp as messaging platform ).

// It is set by the Gateway and used downstream by the Bridge and worker
// to select the correct messaging client for responses.
type Source string

const (
	SourceTelegram Source = "telegram"
	SourceWhatsApp Source = "whatsapp"
)

// Envelope is the JSON contract written by the Go Gateway to Redis.
// It wraps the raw platform payload with metadata needed for routing,
// tracing, and idempotency across the full pipeline.
//
// The payload field carries the unmodified JSON from the platform —
// the Gateway does not parse or transform it.
type Envelope struct {
	Source         Source          `json:"source"`
	IdempotencyKey string          `json:"idempotency_key"`
	ReceivedAt     string          `json:"received_at"`
	Payload        json.RawMessage `json:"payload"`
}
