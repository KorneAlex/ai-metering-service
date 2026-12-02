// Package metrics holds the Metering Service's Prometheus collectors —
// the ADR's observability table plus the RFE's cost-governance metrics
// (RHAIRFE-3984 AC4), minus the two that need their own design: admission-
// state distribution (a maintained counter would drift from Redis loss,
// and a scrape-time key scan is too expensive) and accepted overshoot
// (ledger-derived, better served by the usage API than a gauge).
//
// All money-adjacent metrics are denominated in budget units (BU), the
// service's only currency; a USD view, if the ADR defines a BU→USD
// conversion, belongs to the dashboards consuming these metrics.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// EventsIngested counts CloudEvents by outcome: accepted (settled at
	// least one charge), replayed (a redelivery — nothing settled),
	// unmetered (no policy matched), error (ingest failed).
	EventsIngested = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "metering_cloudevents_ingested_total",
		Help: "CloudEvents processed by the ingest endpoint, by outcome.",
	}, []string{"tenant", "result"})

	// IngestDuration times the whole ingest handler: resolution,
	// settlement, decrements, flag writes.
	IngestDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "metering_cloudevents_ingest_duration_seconds",
		Help:    "End-to-end ingest duration: resolution, settlement, decrements, flag writes.",
		Buckets: prometheus.DefBuckets,
	})

	// EventLag measures how far an event's timestamp trails its ingest —
	// the width of the accepted overshoot window. Buckets span seconds to
	// days: collector batching delays by seconds, outages by hours.
	EventLag = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "metering_usage_event_lag_seconds",
		Help:    "Delay between an event's time and its ingest, per tenant — bounds flag freshness.",
		Buckets: prometheus.ExponentialBuckets(1, 4, 12),
	}, []string{"tenant"})

	// FlagRecomputeDuration times the ingest flag passes: the fold across
	// charges and the write-only-if-changed publish.
	FlagRecomputeDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "metering_flag_recompute_duration_seconds",
		Help:    "Duration of the admission-flag fold and publish after an accounting pass.",
		Buckets: prometheus.DefBuckets,
	})

	// BudgetBalance is the live Redis balance per budget, as of the last
	// write (ingest decrement or renewal refill) — negative is overage.
	// Stale between writes by design; the reconcile loop refreshes it.
	BudgetBalance = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_balance",
		Help: "Current BU balance per budget as of its last write; negative is overage.",
	}, []string{"tenant", "budget"})

	// BudgetOverage mirrors BudgetBalance for the overage amount alone,
	// so alert rules can threshold on it directly.
	BudgetOverage = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_overage",
		Help: "Current BU overage (spend past the opening balance) per budget.",
	}, []string{"tenant", "budget"})

	// Cost-governance gauges (RHAIRFE-3984 AC4). BudgetLimit, BudgetSpent,
	// and BudgetUtilization depend on the opening-balance rules (rollover
	// carry, overage debt), so they are written where those are computed —
	// renewal, reconcile, budget updates, and the utilization API — not at
	// ingest; BudgetRemaining is exact at every balance write.
	BudgetLimit = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_limit",
		Help: "Allocated budget limit (BU) per budget.",
	}, []string{"tenant", "budget"})

	BudgetSpent = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_spent",
		Help: "Current-period spend (BU) per budget: the budget-used figure, refreshed by renewal, reconcile, and the utilization API.",
	}, []string{"tenant", "budget"})

	BudgetRemaining = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_remaining",
		Help: "Remaining budget before the limit (BU), floored at 0 — the negative part is overage, carried by metering_budget_overage.",
	}, []string{"tenant", "budget"})

	BudgetUtilization = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "metering_budget_utilization_ratio",
		Help: "Current-period utilization: spent / opening balance (carry- and debt-adjusted). 0-1 in budget, >1 in overage; 0 when the opening balance is not positive.",
	}, []string{"tenant", "budget"})

	// RequestCost is the per-request token cost (RHAIRFE-3984 AC4 "token
	// cost"): the event's total charged BU — the same per-event bu_cost the
	// usage API's percentiles report — so unmetered events observe 0 and
	// full redeliveries are skipped (their ledger row already counted).
	RequestCost = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "metering_request_cost_bu",
		Help:    "Total BU charged per usage event, by model — the cost-per-request distribution behind the usage API's percentiles.",
		Buckets: prometheus.ExponentialBuckets(10, 2, 20),
	}, []string{"tenant", "model"})

	// SpendTotal is the cumulative spend (RHAIRFE-3984 AC4 "total spend")
	// by model and tenant; a time period is any PromQL window over it
	// (increase(...) over the range).
	SpendTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "metering_spend_bu_total",
		Help: "Cumulative BU charged, by model — total spend; use increase() over a range for period spend.",
	}, []string{"tenant", "model"})
)

// SetBudgetBalance records a budget's balance wherever it is written —
// ingest decrements and renewal refills — keeping the balance, remaining,
// and overage gauges consistent with the Redis counter.
func SetBudgetBalance(tenant, budget string, balance int64) {
	BudgetBalance.WithLabelValues(tenant, budget).Set(float64(balance))
	BudgetOverage.WithLabelValues(tenant, budget).Set(float64(max(0, -balance)))
	BudgetRemaining.WithLabelValues(tenant, budget).Set(float64(max(0, balance)))
}

// SetBudgetPeriod records the period-scoped cost-governance gauges:
// the limit, the current-period spend, and the utilization ratio. opening
// is the carry/debt-adjusted opening balance the renewal rules derive —
// utilization follows the ADR semantics spent/opening (not remaining/
// limit), so a fresh budget reads 0, not 1. Written by renewal, reconcile,
// budget updates, and the utilization API; call after the balance is
// settled so a scrape never sees the period gauges ahead of the balance.
func SetBudgetPeriod(tenant, budget string, limit, opening, spent int64) {
	BudgetLimit.WithLabelValues(tenant, budget).Set(float64(limit))
	BudgetSpent.WithLabelValues(tenant, budget).Set(float64(spent))
	utilization := 0.0
	if opening > 0 {
		utilization = float64(spent) / float64(opening)
	}
	BudgetUtilization.WithLabelValues(tenant, budget).Set(utilization)
}
