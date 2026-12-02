package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestSetBudgetBalance(t *testing.T) {
	SetBudgetBalance("t1", "b1", 500)
	if v := testutil.ToFloat64(BudgetBalance.WithLabelValues("t1", "b1")); v != 500 {
		t.Errorf("balance: got %v, want 500", v)
	}
	if v := testutil.ToFloat64(BudgetRemaining.WithLabelValues("t1", "b1")); v != 500 {
		t.Errorf("remaining: got %v, want 500", v)
	}
	if v := testutil.ToFloat64(BudgetOverage.WithLabelValues("t1", "b1")); v != 0 {
		t.Errorf("overage: got %v, want 0", v)
	}

	// Overage: balance goes negative, remaining floors at 0, overage carries
	// the negative part.
	SetBudgetBalance("t1", "b1", -300)
	if v := testutil.ToFloat64(BudgetBalance.WithLabelValues("t1", "b1")); v != -300 {
		t.Errorf("balance: got %v, want -300", v)
	}
	if v := testutil.ToFloat64(BudgetRemaining.WithLabelValues("t1", "b1")); v != 0 {
		t.Errorf("remaining: got %v, want 0 (floored)", v)
	}
	if v := testutil.ToFloat64(BudgetOverage.WithLabelValues("t1", "b1")); v != 300 {
		t.Errorf("overage: got %v, want 300", v)
	}
}

func TestSetBudgetPeriod(t *testing.T) {
	// Utilization is spent/opening (ADR semantics): a fresh budget with
	// spend reads spent/opening, not remaining/limit.
	SetBudgetPeriod("t2", "b2", 1000, 1000, 250)
	if v := testutil.ToFloat64(BudgetLimit.WithLabelValues("t2", "b2")); v != 1000 {
		t.Errorf("limit: got %v, want 1000", v)
	}
	if v := testutil.ToFloat64(BudgetSpent.WithLabelValues("t2", "b2")); v != 250 {
		t.Errorf("spent: got %v, want 250", v)
	}
	if v := testutil.ToFloat64(BudgetUtilization.WithLabelValues("t2", "b2")); v != 0.25 {
		t.Errorf("utilization: got %v, want 0.25", v)
	}

	// Overage reads >1, not clamped.
	SetBudgetPeriod("t2", "b2", 1000, 1000, 1500)
	if v := testutil.ToFloat64(BudgetUtilization.WithLabelValues("t2", "b2")); v != 1.5 {
		t.Errorf("utilization: got %v, want 1.5 (overage not clamped)", v)
	}

	// A non-positive opening (limit 0, or fully consumed by carried debt)
	// has no meaningful ratio: 0, matching the API leaving it nil.
	SetBudgetPeriod("t2", "b2", 1000, 0, 500)
	if v := testutil.ToFloat64(BudgetUtilization.WithLabelValues("t2", "b2")); v != 0 {
		t.Errorf("utilization: got %v, want 0 for non-positive opening", v)
	}
}

func TestRequestCostAndSpend(t *testing.T) {
	RequestCost.WithLabelValues("t3", "m1").Observe(30)
	RequestCost.WithLabelValues("t3", "m1").Observe(0)
	SpendTotal.WithLabelValues("t3", "m1").Add(30)

	if n := testutil.CollectAndCount(RequestCost, "metering_request_cost_bu"); n != 1 {
		t.Errorf("request cost series: got %d, want 1", n)
	}
	if v := testutil.ToFloat64(SpendTotal.WithLabelValues("t3", "m1")); v != 30 {
		t.Errorf("spend total: got %v, want 30", v)
	}
}
