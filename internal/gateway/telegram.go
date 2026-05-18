package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const maxBodyBytes = 1 << 20 // 1MB — Telegram payloads are never this large

var (
	ErrInvalidToken   = errors.New("invalid webhook token")
	ErrMissingToken   = errors.New("missing webhook token")
	ErrBodyReadFailed = errors.New("failed to read request body")
	ErrInvalidJSON    = errors.New("invalid JSON payload")
	ErrMissingUpdate  = errors.New("missing update_id in payload")
)

// TelegramRequest holds the validated, parsed data extracted from
// an incoming Telegram webhook request.
type TelegramRequest struct {
	UpdateID int64
	RawBody  []byte
}

// Validator handles Telegram-specific request validation.
// It knows about Telegram's authentication mechanism and payload structure
type Validator struct {
	secretToken string
}

func NewValidator(secretToken string) *Validator {
	return &Validator{secretToken: secretToken}
}

// Validate authenticates and parses an incoming Telegram webhook request.
// It returns a TelegramRequest with the update_id and raw body extracted,
// or a sentinel error if validation fails.
//
// Validation order matters: token check is cheap and rejects unauthenticated
// requests before reading the body.
func (v *Validator) Validate(r *http.Request) (TelegramRequest, error) {
	// 1. Authenticate before reading the body
	token := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if token == "" {
		return TelegramRequest{}, ErrMissingToken
	}
	if token != v.secretToken {
		return TelegramRequest{}, ErrInvalidToken
	}

	// 2. Read body with size limit — protects against malformed large requests
	limited := io.LimitReader(r.Body, maxBodyBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		return TelegramRequest{}, fmt.Errorf("%w: %s", ErrBodyReadFailed, err)
	}
	defer r.Body.Close()

	// 3. Extract update_id — the only field the Gateway needs from the payload
	var update struct {
		UpdateID int64 `json:"update_id"`
	}
	if err := json.Unmarshal(body, &update); err != nil {
		return TelegramRequest{}, fmt.Errorf("%w: %s", ErrInvalidJSON, err)
	}
	if update.UpdateID == 0 {
		return TelegramRequest{}, ErrMissingUpdate
	}

	return TelegramRequest{
		UpdateID: update.UpdateID,
		RawBody:  body,
	}, nil
}
