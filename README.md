# AI Metering Service

Usage metering and budget enforcement for AI Gateway. This repository contains two components:

## Metering Service (Go)

An event-driven accounting service that owns all budget logic: pricing, policy resolution, balance tracking, and admission flag computation. It ingests usage events as CloudEvents from the OTEL pipeline, prices them against rate tables, persists them to PostgreSQL, and writes precomputed admission flags to Redis.

**Key responsibilities:**
- Manage rates, budgets, and budget policies via REST API
- Price usage events against versioned rate tables
- Maintain balance counters and derive admission flags (`allow` / `over` / `deny`)
- Serve usage query and reporting APIs
- Support embedded (self-contained) and federated (external metering platform) modes

## Metering Admission (Rust crate)

A library crate that Praxis (the AI Gateway proxy) links to read admission flags from Redis. The crate owns the Redis key layout, value encoding, and key escaping so that Praxis contains no key names and a layout change does not require a Praxis release.

**Key responsibilities:**
- Read admission flags per (identity, resource) pair from Redis
- Fold every identity level's flag (user, groups, organization, tenant) most restrictively: `deny` beats `over` beats `allow`
- Return the folded admission state to Praxis for enforcement

## REST API

All management endpoints require the `X-Tenant` header.

### Rates

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/api/v1/rates` | List all rates |
| `GET` | `/api/v1/rates/{id}` | Get a rate by name |
| `POST` | `/api/v1/rates` | Create a rate |
| `PUT` | `/api/v1/rates/{id}` | Update a rate |
| `DELETE` | `/api/v1/rates/{id}` | Delete a rate |

### Budgets

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/api/v1/budgets` | List all budgets |
| `GET` | `/api/v1/budgets/{id}` | Get a budget by name |
| `POST` | `/api/v1/budgets` | Create a budget |
| `PUT` | `/api/v1/budgets/{id}` | Update a budget |
| `DELETE` | `/api/v1/budgets/{id}` | Delete a budget |

### Budget Policies

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/api/v1/budget_policies` | List all policies |
| `GET` | `/api/v1/budget_policies/{id}` | Get a policy by ID |
| `POST` | `/api/v1/budget_policies` | Create a policy |
| `PUT` | `/api/v1/budget_policies/{id}` | Update a policy |
| `DELETE` | `/api/v1/budget_policies/{id}` | Delete a policy |

### Usage

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/api/v1/usage` | Aggregated usage with flexible grouping and time bucketing (admin) |
| `GET` | `/api/v1/usage/me` | Self-scoped usage for the authenticated caller |

### Events

| Method | Endpoint | Description |
|--------|----------|-------------|
| `POST` | `/api/v1/events` | Ingest CloudEvent usage events |

## Metrics

The service exposes Prometheus metrics on `GET /metrics` (no tenant scope — scraped directly, never proxied through Praxis).

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `metering_cloudevents_ingested_total` | counter | `tenant`, `result` | CloudEvents processed by the ingest endpoint. `result` is `accepted` (settled at least one charge), `replayed` (a redelivery — nothing settled), `unmetered` (no policy matched; the event meters at 0 BU), or `error` |
| `metering_cloudevents_ingest_duration_seconds` | histogram | — | End-to-end ingest duration: resolution, settlement, balance decrements, flag writes |
| `metering_usage_event_lag_seconds` | histogram | `tenant` | Delay between an event's `time` and its ingest — the width of the accepted overshoot window. Buckets span seconds to days |
| `metering_flag_recompute_duration_seconds` | histogram | — | Duration of the admission-flag fold and publish after an accounting pass |
| `metering_budget_balance` | gauge | `tenant`, `budget` | Current BU balance per budget as of its last write (ingest decrement or renewal refill); negative is overage. Stale between writes by design — the reconcile loop refreshes it |
| `metering_budget_overage` | gauge | `tenant`, `budget` | Current BU overage (spend past the opening balance) per budget, for direct alert thresholds |

Alerting is handled by the operator's existing Prometheus/Alertmanager infrastructure; recommended starting points are budget overage growth and sustained event lag.

## Running

```bash
make run        # start the service against .local/config.yaml
make test       # unit tests
make test-e2e   # e2e tests (requires the service, PostgreSQL, and Redis to be up)
```

> **Note:** always run the e2e suite with `-count=1` (as `make test-e2e` does).
> The tests depend on a running service and live data stores, which are not part
> of the test binary's cache key — a plain `go test ./e2e-tests/` can replay a
> stale cached result and print a pass without sending any requests.

## Architecture

```
Client → Praxis → Redis (admission read via crate)
                     ↑
           Metering Service (sole writer)
                     ↑
           OTEL Collector (CloudEvents)
                     ↑
                  Praxis (usage emission)
```

Praxis reads a single flag per request. The Metering Service is the only writer. Accounting is asynchronous — usage is priced and persisted after the response, and flags are updated when balances change.

## Project Layout

```
├── cmd/                    # Go entrypoints
├── internal/               # Go packages (handlers, store, config, server)
├── migrations/             # PostgreSQL schema migrations
├── deploy/                 # Deployment manifests
├── metering-admission/     # Rust admission crate (linked by Praxis)
│   ├── Cargo.toml
│   └── src/
├── go.mod
├── go.sum
└── Dockerfile
```
