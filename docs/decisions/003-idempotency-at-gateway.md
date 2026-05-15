# ADR 003 — Idempotency Enforcement at the Gateway Layer

## Status

Resolved

## Date

15-05-2026

## Context

Telegram's webhook delivery guarantee is at-least-once. If Telegram does not
receive a `200 OK` within a few seconds, it retries the same update — potentially
multiple times. Each retry carries the same `update_id`.

Without deduplication, each retry would enqueue a separate job, causing the
ARQ worker to process the same user message multiple times and create duplicate
expense records.

The existing Django webhook solves this by checking `update_id` against Redis
before enqueuing. We needed to decide where this responsibility lives in the
new architecture.

## Decision

The Go Gateway is responsible for idempotency enforcement.

On every incoming request:

1. Extract `update_id` from the Telegram payload
2. Check Redis for key `idempotency:{update_id}`
3. If the key exists → return `200 OK` immediately, do not enqueue
4. If the key does not exist → set `idempotency:{update_id}` with 24-hour TTL, then enqueue

The 24-hour TTL matches Telegram's maximum retry window — after 24 hours,
Telegram stops retrying a failed delivery.

**The check happens before enqueuing (at-most-once semantics).**

If the process fails between setting the key and enqueuing, the message is lost.
The alternative — setting the key after enqueuing — risks processing the same
message twice. In a personal finance system, a duplicate expense is worse than
a lost message the user can resend manually.

This is the same tradeoff the original Django webhook made. We carry it forward
explicitly.

## Why the Gateway and not another layer

| Layer | Problem with placing idempotency here |
| --- | --- |
| Python Bridge | The Bridge would need to know about Telegram's `update_id` — platform-specific knowledge in an infrastructure component |
| ARQ Worker | The worker runs after the job is already enqueued — too late to prevent duplicate jobs |
| **Go Gateway** | First component to see the request. Enforces the guarantee at the earliest possible point |

The earlier a duplicate is detected, the less work the system does.
Enforcing at the Gateway means the Bridge and worker never see a duplicate.

## Consequences

**Gained:**

- Bridge and worker are guaranteed to never process the same `update_id` twice
- Deduplication adds ~1ms (one Redis round-trip) to the Gateway's critical path
- The `idempotency_key` field in the envelope provides traceability even after
  the check passes

**Resigned:**

- At-most-once delivery: a failure between key-set and enqueue loses the message
- The Gateway has a hard dependency on Redis being available for idempotency checks
  (mitigated: if Redis is down, the Gateway returns 200 OK and logs the error,
  same fault-tolerance behavior as the original Django webhook)
