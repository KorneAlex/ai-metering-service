# AI Metering Service testing requirements

This document tracks the testing responsibilities for RHAI-58859. It applies to
the `v2` service and admission crate. Product onboarding and pipeline integration
need to be completed with the platform and DevTestOps teams.

## Ownership boundary

| Owner | Responsibilities to test |
| --- | --- |
| Metering service team | Service APIs, CloudEvent ingestion, event-time pricing, idempotent settlement, balances, admission flag writes, renewal, reconciliation, and metrics. |
| Admission crate team | Redis key compatibility with the service, identity and resource matching, state folding, and read failures. |
| Module operator team | Module CRD schema, module CR reconciliation and status, application operands, workload webhooks, and upgrades. The module operator reads platform CRs; it does not create or reconcile DSC, DSCI, or other platform CRs. |
| Platform operator team | DSC/DSCI/platform CR lifecycle, deployment of the module operator and its ServiceAccount/RBAC through Helm or Kustomize, environment injection, and aggregation of module status. |
| QE and DevTestOps | Product E2E coverage and Components-Testing pipeline onboarding, using the platform/module split in the E2E Testing Responsibilities document. |

The module operator is not in this repository yet. Its tests belong with that
operator; product E2E tests should cover the boundary between the two operators
without making both suites own the same reconciliation behavior.

## Coverage matrix

| Level | Contract | Current evidence | Remaining work |
| --- | --- | --- | --- |
| Unit | Rate matching, BU arithmetic, policy resolution, and period renewal | `internal/accounting/accounting_test.go`, `internal/balance/renewal_test.go`, `internal/period/period_test.go` | Add explicit event-time rate selection and overflow cases if not covered when the rate-history contract is finalized. |
| Functional | Event validation, management APIs, usage and utilization queries | `internal/handler/*_test.go`, `e2e-tests/mgmt_test.go`, `e2e-tests/usage_test.go` | Verify tenant authorization and negative inputs against the final API specification. |
| Integration | One CloudEvent produces one durable charge and one balance decrement; replay produces neither; the Go writer and Rust reader agree on keys and states | `internal/handler/events_test.go`, `e2e-tests/metrics_test.go`, `e2e-tests/admission_test.go`, `e2e-tests/crate_test.go` | Add concurrent duplicate-delivery coverage with PostgreSQL and Redis. Keep the crate tests mandatory when Cargo is available rather than treating a skip as a passing contract test. |
| Regression | Exact-limit, soft overage, multiple budgets, renewal, and Redis balance rebuild | `e2e-tests/admission_test.go`, `e2e-tests/renewal_test.go`, `internal/balance/renewal_test.go` | Add restart/upgrade and late-event recovery scenarios as the deployment and replay contracts settle. |
| Product E2E | Enabling the component through DSC deploys the module and operands; inference produces usage; the next admission read reflects the accounted state; disabling it cleans up owned resources | The in-repository E2E suite covers the service and admission crate, not DSC/module deployment | Add this scenario to the RHOAI product suite after the module operator and gateway integration are available. |
| Observability | `/metrics` reflects ingest outcomes, usage lag, flag updates, budget state, and spend | `internal/metrics/metrics_test.go`, `e2e-tests/metrics_test.go` | RHAI-58857 must add a product PodMonitor or ServiceMonitor with `monitoring.opendatahub.io/scrape: "true"`; then verify the target is discovered and scraped. |

## Execution and pipeline gates

1. Run `make test` for Go unit and handler tests and `make test-rust` for the
   admission crate on each change. A missing Cargo toolchain should be reported
   as an environment failure, not a successful admission contract test.
2. Run `make test-e2e` against a disposable service, PostgreSQL, and Redis or
   Valkey. The target uses `-count=1` because these tests depend on live state
   outside the Go test cache. The crate E2E tests require Cargo.
3. Onboard the component suite to the RHOAI Components-Testing pipeline for
   nightlies and release candidates. Record the image under test, test command,
   required services, timeout, test owner, and result artifact locations in
   that pipeline's configuration.
4. Publish JUnit results and diagnostic logs for failures, with credentials and
   personal usage data removed. Demonstrate a passing nightly and release
   candidate run before considering the pipeline onboarding complete.

The `v2` branch has no CI workflow or Components-Testing configuration today.
The existing `Makefile` supplies test commands, but pipeline registration and
execution against product images remain separate onboarding work.

## Open dependencies

- Confirm the module operator source repository and apply the platform/module
  E2E ownership agreement there.
- Confirm the final API and admission failure behavior before writing tests
  that would freeze unsettled semantics.
- Identify the Components-Testing configuration repository and the nightly and
  release candidate image references with DevTestOps.
