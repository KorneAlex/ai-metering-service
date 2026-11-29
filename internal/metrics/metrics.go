// Package metrics holds the Metering Service's Prometheus collectors —
// the ADR's observability table, minus the two that need their own design:
// admission-state distribution (a maintained counter would drift from Redis
// loss, and a scrape-time key scan is too expensive) and accepted overshoot
// (ledger-derived, better served by the usage API than a gauge).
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
)

// SetBudgetBalance records a budget's balance wherever it is written —
// ingest decrements and renewal refills — keeping the balance and overage
// gauges consistent with the Redis counter.
func SetBudgetBalance(tenant, budget string, balance int64) {
	BudgetBalance.WithLabelValues(tenant, budget).Set(float64(balance))
	BudgetOverage.WithLabelValues(tenant, budget).Set(float64(max(0, -balance)))
}
