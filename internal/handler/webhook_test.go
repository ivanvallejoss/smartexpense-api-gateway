package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/contract"
	"github.com/ivanvallejoss/smartexpense-api-gateway/internal/gateway"
)

// =========================================================================
// Mocks
// =========================================================================

type mockChecker struct {
	isDuplicate bool
	err         error
}

func (m *mockChecker) IsDuplicate(_ context.Context, _ string) (bool, error) {
	return m.isDuplicate, m.err
}

type mockQueue struct {
	published [][]byte
	err       error
}

func (m *mockQueue) Publish(_ context.Context, payload []byte) error {
	if m.err != nil {
		return m.err
	}
	m.published = append(m.published, payload)
	return nil
}

// =========================================================================
// Helpers
// =========================================================================

const (
	testSecret  = "test-secret"
	validBody   = `{"update_id": 42, "message": {"text": "cafe 2500"}}`
	invalidBody = `{"no_update_id": true}`
)

func buildRequest(method, body, token string) *http.Request {
	req := httptest.NewRequest(method, "/webhook/telegram", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", token)
	}
	return req
}

func newHandler(checker *mockChecker, queue *mockQueue) *WebhookHandler {
	return NewWebhookHandler(
		gateway.NewValidator(testSecret),
		checker,
		queue,
	)
}

// =========================================================================
// Tests
// =========================================================================
// TestHandleTelegram verifies the handler's behavioral contracts:
//
// Authentication contracts:
//   - [C1] Valid POST with correct token and payload is enqueued (happy path)
//   - [C2] Non-POST requests are rejected with 405 before any processing
//   - [C3] Requests without a token are rejected with 401
//   - [C4] Requests with an invalid token are rejected with 401
//
// Fault tolerance contracts (200 OK, not enqueued):
//   - [C5] Payloads missing update_id return 200 — prevents Telegram retry storm
//   - [C6] Duplicate update_id returns 200 — idempotency guarantee
//   - [C7] Idempotency check failure returns 200 — Redis degradation is silent
//   - [C8] Queue publish failure returns 200 — Redis degradation is silent
//
// C5, C7, C8 follow the same fault-tolerance rationale as the original
// Django webhook. See /docs/003-idempotency-at-gateway.

func TestHandleTelegram(t *testing.T) {
	cases := []struct {
		name   string
		method string
		body   string
		token  string

		checkerDuplicate bool
		checkerErr       error
		queueErr         error

		expectedStatus   int
		expectedEnqueued int
		expectedSource   contract.Source
	}{
		{
			name:             "happy path — valid request is enqueued",
			method:           http.MethodPost,
			body:             validBody,
			token:            testSecret,
			expectedStatus:   http.StatusOK,
			expectedEnqueued: 1,
			expectedSource:   contract.SourceTelegram,
		},
		{
			name:             "wrong http method — 405",
			method:           http.MethodGet,
			body:             validBody,
			token:            testSecret,
			expectedStatus:   http.StatusMethodNotAllowed,
			expectedEnqueued: 0,
		},
		{
			name:             "missing token — 401",
			method:           http.MethodPost,
			body:             validBody,
			token:            "",
			expectedStatus:   http.StatusUnauthorized,
			expectedEnqueued: 0,
		},
		{
			name:             "invalid token — 401",
			method:           http.MethodPost,
			body:             validBody,
			token:            "wrong-secret",
			expectedStatus:   http.StatusUnauthorized,
			expectedEnqueued: 0,
		},
		{
			name:             "missing update_id — 200, not enqueued",
			method:           http.MethodPost,
			body:             invalidBody,
			token:            testSecret,
			expectedStatus:   http.StatusOK,
			expectedEnqueued: 0,
		},
		{
			name:             "duplicate update — 200, not enqueued",
			method:           http.MethodPost,
			body:             validBody,
			token:            testSecret,
			checkerDuplicate: true,
			expectedStatus:   http.StatusOK,
			expectedEnqueued: 0,
		},
		{
			name:             "idempotency check fails — 200, not enqueued",
			method:           http.MethodPost,
			body:             validBody,
			token:            testSecret,
			checkerErr:       context.DeadlineExceeded,
			expectedStatus:   http.StatusOK,
			expectedEnqueued: 0,
		},
		{
			name:             "queue publish fails — 200, not enqueued",
			method:           http.MethodPost,
			body:             validBody,
			token:            testSecret,
			queueErr:         context.DeadlineExceeded,
			expectedStatus:   http.StatusOK,
			expectedEnqueued: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checker := &mockChecker{isDuplicate: tc.checkerDuplicate, err: tc.checkerErr}
			queue := &mockQueue{err: tc.queueErr}
			h := newHandler(checker, queue)

			req := buildRequest(tc.method, tc.body, tc.token)
			rr := httptest.NewRecorder()

			h.HandleTelegram(rr, req)

			// Assert status code
			if rr.Code != tc.expectedStatus {
				t.Errorf("status: got %d, want %d", rr.Code, tc.expectedStatus)
			}

			// Assert queue length
			if len(queue.published) != tc.expectedEnqueued {
				t.Errorf("enqueued: got %d, want %d", len(queue.published), tc.expectedEnqueued)
			}

			// Assert envelope contents when something was enqueued
			if tc.expectedEnqueued > 0 {
				var envelope contract.Envelope
				if err := json.Unmarshal(queue.published[0], &envelope); err != nil {
					t.Fatalf("failed to unmarshal envelope: %v", err)
				}
				if envelope.Source != tc.expectedSource {
					t.Errorf("source: got %q, want %q", envelope.Source, tc.expectedSource)
				}
				if envelope.IdempotencyKey == "" {
					t.Error("idempotency_key must not be empty")
				}
				if envelope.ReceivedAt == "" {
					t.Error("received_at must not be empty")
				}
				if len(envelope.Payload) == 0 {
					t.Error("payload must not be empty")
				}
			}
		})
	}
}
