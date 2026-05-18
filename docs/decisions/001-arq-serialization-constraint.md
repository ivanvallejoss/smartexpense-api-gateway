# ADR 001 — ARQ Serialization Constraint and Bridge Adapter

## Status

Resolved

## Date

15-05-2026

## Context

The goal of this project is to replace the Django webhook receiver in SmartExpense
with a Go API Gateway. The existing system works as follows:

1. Django receives the Telegram webhook payload
2. Django calls `await redis.enqueue_job("process_telegram_message", payload)`
3. The ARQ worker picks up the job and processes it

The assumption was that Go could write directly to the ARQ queue in Redis,
replacing steps 1 and 2 entirely.

To validate this assumption, we inspected the Redis instance while the system
was running with the ARQ worker stopped — to capture a job in-flight before
it was consumed:

```bash
redis-cli -p 6389 KEYS "arq:*"
# arq:queue       → TYPE: zset (sorted set)
# arq:job:{id}    → TYPE: string
# arq:result:{id} → TYPE: string

redis-cli -p 6389 GET arq:result:c44f4c718f7147428489a841a20eb93e
# "\x80\x04\x95..." ← Python pickle protocol 4 signature
```

The inspection revealed two critical facts:

**Fact 1:** ARQ stores pending jobs in a sorted set (`ZADD`), not a list (`LPUSH`).
The score is the enqueue timestamp used for job ordering and scheduling.

**Fact 2:** ARQ serializes job payloads using Python pickle protocol 4 by default.
The `\x80\x04` byte sequence is the unambiguous signature of this format.

ARQ's serialization is not limited to the user payload. It wraps it in an
internal job object with the following structure:
function:     "process_telegram_message"
args:         { update_id, message, ... }
job_id:       "c44f4c718f7147428489a841a20eb93e"
enqueue_time: timestamp
score:        float, used for sorted set ordering
queue:        "arq:queue"
status:       job lifecycle state

Any component writing directly to ARQ must produce this full structure —
not just the payload — in the correct format.

> ARQ documentation on serialization: [TODO: add link to ARQ serialization docs]

## Decision

We introduce a **Python Bridge Adapter** as a thin layer between the Go Gateway
and the ARQ worker.

The data flow becomes:
Telegram
│
▼
Go Gateway        ← validates token, checks idempotency, returns 200 OK
│
│  LPUSH (JSON envelope)
▼
Redis LIST        ← key: "smartexpense:incoming"
│
│  BLPOP
▼
Python Bridge     ← reads JSON, calls arq.enqueue_job() natively
│
│  ZADD (pickle, internal ARQ schema)
▼
arq:queue         ← unchanged
│
▼
ARQ Worker        ← unchanged, processes jobs as before

Go writes a JSON envelope to `smartexpense:incoming` (a standard Redis list).
The Bridge is a lightweight async consumer (~30 lines) that reads from that list
and re-enqueues into ARQ using the native Python ARQ client, which handles
both pickle serialization and the internal job schema correctly.

The ARQ worker requires zero modifications.

## Alternatives Considered

### Option A — Go writes pickle directly

Pickle is Python's native serialization format and is not designed to be
produced by other languages. Implementing a pickle serializer in Go would
require replicating Python's internal object model.

Rejected: fragile, unmaintainable, and outside the scope of this project.

### Option B — Go forwards HTTP to Django

The existing Django webhook stays in place and Go acts as a reverse proxy,
forwarding requests to Django before enqueuing.

Rejected: Django remains in the critical path. The latency improvement that
motivated Go as a Gateway is lost entirely.

### Option C — ARQ configured with msgpack, Go speaks msgpack

ARQ supports custom serializers via `job_serializer` and `job_deserializer`
parameters on both `create_pool()` and `WorkerSettings`. Msgpack is a
language-agnostic binary format with mature Go libraries, making it a
legitimate bridge between both runtimes.

```python
# WorkerSettings with msgpack
class WorkerSettings:
    functions = [process_telegram_message]
    job_serializer = msgpack.packb
    job_deserializer = lambda b: msgpack.unpackb(b, raw=False)
```

This was seriously considered. However, it solves only the serialization
format — not the schema coupling problem.

Go would still need to construct the full internal ARQ job object
(function name, job_id, enqueue_time, score, queue, status) with the
correct field names and types, then serialize it as msgpack. This creates
a hard dependency on ARQ's internal schema in the Go codebase.

The risk: if ARQ modifies its internal job schema in a future version,
Go silently produces malformed jobs. The worker fails to deserialize them
with no compile-time or startup warning — the failure surface is a running
production system.

Additionally, changing the serializer on a live system requires ensuring
no jobs with the old serialization scheme remain in the queue — an
operational constraint noted explicitly in ARQ's documentation.

Rejected: resolves the format constraint but introduces schema coupling
and operational risk that outweigh the benefit of eliminating the Bridge.

### Option D — Redis Streams instead of a List

Redis Streams provide consumer groups, acknowledgment, and replay — a more
robust transport than a plain list.

Rejected: adds operational complexity without proportional benefit at the
current scale. The plain list with BLPOP is sufficient and easier to
reason about. Streams remain a valid upgrade path if reliability
requirements increase.

### Option E — Selected: JSON List + Python Bridge

Go writes what it knows (JSON). Python speaks ARQ's internal language
(pickle + schema). The Bridge is the only component that knows about
ARQ internals — and it is written in Python, the same language as ARQ,
so that coupling is natural and safe.

## Consequences

**Gained:**

- Go Gateway has zero dependency on ARQ internals or serialization format
- The ARQ worker is completely unchanged — no regression risk
- The Bridge is the only component coupled to ARQ's internal schema,
  and it is written in the same language as ARQ
- If ARQ is replaced in the future, only the Bridge changes
- Adding a new messaging platform (WhatsApp) requires no changes to the
  Bridge's ARQ integration — only a new source in the JSON envelope

**Resigned:**

- One additional component to deploy and monitor
- Message latency increases by one BLPOP round-trip (~1ms on local network)
- The Bridge introduces a new failure point between Go and ARQ
- At-most-once delivery semantics: if the Bridge crashes after BLPOP but
  before enqueue_job, the message is lost (mitigated by ARQ's own retry logic
  once the job is successfully enqueued)

**Redis partitioning:**

The Gateway uses two Redis clients against the same instance,
respecting the database partitioning scheme defined in SmartExpense:

- `db 0` for the job queue (`smartexpense:incoming`)
- `db 2` for idempotency keys

This decision is documented in
`backend/services/infrastructure/redis_client.py` — the Gateway
treats that file as the source of truth for Redis database assignments.
  