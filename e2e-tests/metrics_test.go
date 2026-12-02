package e2e_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scrapeMetrics fetches /metrics and returns every sample of the named
// series as label-string -> value. /metrics is process-global (no tenant
// scope), so assertions must be label-specific — unique budget ids and
// model names — to stay isolated from the rest of the suite.
func scrapeMetrics(t *testing.T, series string) map[string]float64 {
	t.Helper()
	resp, err := http.Get(baseURL() + "/metrics")
	if err != nil {
		t.Fatalf("scrape /metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("scrape /metrics: status %d", resp.StatusCode)
	}

	samples := make(map[string]float64)
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, series) {
			continue
		}
		// <name>{<labels>} <value> — sample lines only; HELP/TYPE lines
		// start with '#'.
		idx := strings.LastIndexByte(line, ' ')
		if idx < 0 || !strings.Contains(line[:idx], "{") {
			continue
		}
		value, err := strconv.ParseFloat(line[idx+1:], 64)
		if err != nil {
			continue
		}
		labels := strings.TrimSuffix(strings.TrimPrefix(line[:idx], series+"{"), "}")
		samples[canonicalLabels(labels)] = value
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan /metrics: %v", err)
	}
	return samples
}

// canonicalLabels sorts the comma-separated k="v" pairs so lookups do not
// depend on Prometheus's label emission order (alphabetical by name).
func canonicalLabels(labels string) string {
	parts := strings.Split(labels, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func metricValue(t *testing.T, series, labels string) float64 {
	t.Helper()
	samples := scrapeMetrics(t, series)
	v, ok := samples[canonicalLabels(labels)]
	if !ok {
		t.Fatalf("series %s{%s} not found in /metrics (samples: %v)", series, labels, samples)
	}
	return v
}

// metricValueOrZero reads a baseline that may legitimately not exist yet:
// on a fresh server process, a cumulative series appears only after its
// first write, so a pre-ingest baseline reads as 0.
func metricValueOrZero(t *testing.T, series, labels string) float64 {
	t.Helper()
	samples := scrapeMetrics(t, series)
	return samples[canonicalLabels(labels)]
}

func assertMetricValue(t *testing.T, series, labels string, want float64) {
	t.Helper()
	got := metricValue(t, series, labels)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s{%s}: got %v, want %v", series, labels, got, want)
	}
}

func assertMetricAtLeast(t *testing.T, series, labels string, min float64) {
	t.Helper()
	got := metricValue(t, series, labels)
	if got < min {
		t.Fatalf("%s{%s}: got %v, want >= %v", series, labels, got, min)
	}
}

// The cost-governance metrics (RHAIRFE-3984 AC4): budget limit, spent,
// remaining, and utilization per budget, plus per-request cost and
// cumulative spend by model. Budget/remaining/overage are exact at every
// balance write (ingest); limit/spent/utilization refresh where the
// opening balance is computed — here, the utilization API.
func TestCostGovernanceMetrics(t *testing.T) {
	cleanup()

	rate := map[string]any{
		"name":  "e2e-metrics-rate",
		"items": []map[string]any{{"resource": map[string]string{}, "costs": map[string]int64{"input_tokens": 3}}},
	}
	resp := doRequest(t, "POST", "/api/v1/rates", rate)
	requireStatus(t, resp, http.StatusCreated)
	var rateCreated map[string]any
	json.Unmarshal(readBody(t, resp), &rateCreated)
	rateID := rateCreated["metadata"].(map[string]any)["id"].(string)

	// First period (anchored 10 days ago): opening = limit, no carry.
	resp = doRequest(t, "POST", "/api/v1/budgets", map[string]any{
		"name": "e2e-metrics-budget", "limit": 5000,
		"period_start":    time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339),
		"period_duration": "P1M", "renewal_type": "drain",
	})
	requireStatus(t, resp, http.StatusCreated)
	var budgetCreated map[string]any
	json.Unmarshal(readBody(t, resp), &budgetCreated)
	budgetID := budgetCreated["metadata"].(map[string]any)["id"].(string)

	resp = doRequest(t, "POST", "/api/v1/budget_policies", map[string]any{
		"budget_ref": budgetID,
		"rate_ref":   rateID,
		"subjects":   []map[string]string{{"kind": "tenant", "name": tenant}},
	})
	requireStatus(t, resp, http.StatusCreated)
	resp.Body.Close()

	event := map[string]any{
		"specversion": "1.0",
		"id":          "evt-metrics-1",
		"source":      "praxis/praxis-pod-e2e-0",
		"type":        "io.opendatahub.aigateway.usage.v1",
		"time":        time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"request_id": "evt-metrics-1",
			"identity":   map[string]any{"user": "alice", "tenant": tenant},
			"resource":   map[string]string{"model": "e2e-metrics-model"},
			"usage":      map[string]int64{"input_tokens": 100},
		},
	}
	// --- Baselines for the cumulative series: the histogram and spend
	// counter live in the server process, so earlier suite runs against the
	// same labels may have already written them — assert deltas around this
	// test's own ingests, taken BEFORE the ingest below.
	budgetLabels := fmt.Sprintf("tenant=%q,budget=%q", tenant, budgetID)
	modelLabels := fmt.Sprintf("tenant=%q,model=%q", tenant, "e2e-metrics-model")
	costSumBefore := metricValueOrZero(t, "metering_request_cost_bu_sum", modelLabels)
	costCountBefore := metricValueOrZero(t, "metering_request_cost_bu_count", modelLabels)
	spendBefore := metricValueOrZero(t, "metering_spend_bu_total", modelLabels)

	resp = doRequest(t, "POST", "/api/v1/events", event)
	requireStatus(t, resp, http.StatusNoContent)
	resp.Body.Close()

	// --- Ingest-exact gauges: 100 tokens * 3 BU = 300 charged; balance and
	// remaining are 5000 - 300 = 4700 without any utilization read.
	assertMetricValue(t, "metering_budget_balance", budgetLabels, 4700)
	assertMetricValue(t, "metering_budget_remaining", budgetLabels, 4700)
	assertMetricValue(t, "metering_budget_overage", budgetLabels, 0)

	// --- One request at 300 BU: one histogram sample, 300 BU of spend.
	assertMetricValue(t, "metering_request_cost_bu_sum", modelLabels, costSumBefore+300)
	assertMetricValue(t, "metering_request_cost_bu_count", modelLabels, costCountBefore+1)
	assertMetricValue(t, "metering_spend_bu_total", modelLabels, spendBefore+300)

	// --- A full redelivery settles nothing: no second histogram sample, no
	// second spend increment.
	resp = doRequest(t, "POST", "/api/v1/events", event)
	requireStatus(t, resp, http.StatusNoContent)
	resp.Body.Close()
	assertMetricValue(t, "metering_request_cost_bu_count", modelLabels, costCountBefore+1)
	assertMetricValue(t, "metering_request_cost_bu_sum", modelLabels, costSumBefore+300)
	assertMetricValue(t, "metering_spend_bu_total", modelLabels, spendBefore+300)

	// --- The outcome label: the charged delivery reads accepted, the
	// replay reads replayed (cumulative counters, so >= 1).
	assertMetricAtLeast(t, "metering_cloudevents_ingested_total",
		fmt.Sprintf("tenant=%q,result=%q", tenant, "accepted"), 1)
	assertMetricAtLeast(t, "metering_cloudevents_ingested_total",
		fmt.Sprintf("tenant=%q,result=%q", tenant, "replayed"), 1)

	// --- Period gauges: refreshed by the utilization read — limit 5000,
	// spent 300, utilization 300/5000 = 0.06 (spent/opening, first period).
	resp = doRequest(t, "GET", "/api/v1/budgets/"+budgetID+"/utilization", nil)
	requireStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	assertMetricValue(t, "metering_budget_limit", budgetLabels, 5000)
	assertMetricValue(t, "metering_budget_spent", budgetLabels, 300)
	assertMetricValue(t, "metering_budget_utilization_ratio", budgetLabels, 0.06)
}
