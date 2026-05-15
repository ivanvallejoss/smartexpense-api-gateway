# ADR 002 — JSON Envelope Contract Between Gateway and Bridge

## Status

Resolved

## Date

15-05-2026

## Context

The Go Gateway needs to communicate with the Python Bridge Adapter via Redis.
We needed to define the exact JSON structure that Go writes and the Bridge reads.

Two design pressures shaped this decision:

1. **Neutrality:** The Gateway should not know about Telegram, WhatsApp,
   or any messaging platform. It is infrastructure, not business logic.

2. **Extensibility:** WhatsApp Business API integration is a planned future
   feature. The contract must support multiple messaging sources without
   requiring changes to the Gateway.

## Decision

The Gateway writes the following JSON envelope to Redis:

```json
{
  "source": "telegram",
  "idempotency_key": "423934621",
  "received_at": "2026-05-15T10:30:00Z",
  "payload": {
    "update_id": 423934621,
    "message": {
      "message_id": 293,
      "from": { "id": 123456789, "username": "ivanvallejoss" },
      "chat": { "id": 123456789, "type": "private" },
      "text": "cafe 2500"
    }
  }
}
```

| Field | Type | Responsibility |
| --- | --- | --- |
| `source` | `string` | Identifies the messaging platform. Currently `"telegram"`, extensible to `"whatsapp"` and others without Gateway changes |
| `idempotency_key` | `string` | The platform-specific deduplication key (`update_id` for Telegram). Included for traceability even though the Gateway already checked it |
| `received_at` | `string` (ISO 8601) | Timestamp of when the Gateway received the request. Enables end-to-end latency measurement |
| `payload` | `object` | The raw, unmodified JSON from the platform. The Bridge and worker receive it exactly as Telegram sent it |

**The `payload` field is intentionally unprocessed.**

The Gateway has no knowledge of expenses, users, or message parsing.
Parsing `"cafe 2500"` is the ARQ worker's responsibility and remains there.
Touching the payload in Go would introduce business logic into infrastructure.

## Alternatives Considered

### Option A — Go routes by platform to separate workers

Go inspects the `source` and pushes to different Redis queues per platform.

Rejected: this makes the Gateway a business logic component. Every new platform
requires a Gateway change. Infrastructure should not know about platforms.

### Option B — Bridge handles routing

The Bridge reads the envelope and decides which worker to call.

Rejected: the Bridge's only responsibility is format translation (JSON → pickle).
Adding routing logic mixes two concerns in one component.

### Option C — Selected: source field in envelope, worker handles routing

Go adds `source` and forwards everything. The worker (or a future abstraction
layer) uses `source` to determine how to send the response back to the user.

The ARQ worker currently ignores `source` — it processes all messages the same way.
When WhatsApp support is added, the worker will use `source` to select the
correct messaging client for the response.

## Consequences

**Gained:**

- Gateway is fully platform-agnostic — adding WhatsApp requires zero Gateway changes
- The envelope carries enough context for debugging across all system layers
- `received_at` enables latency observability without additional instrumentation

**Resigned:**

- The worker must eventually be refactored to use `source` for multi-platform support
- The `payload` structure differs per platform — the Bridge and worker must handle
  platform-specific shapes
  