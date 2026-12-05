package test

import (
	"math"
	"testing"
	"time"

	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/overview"
)

func TestOrdinaryRowsRejectUnbackfilledFees(t *testing.T) {
	now := time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)
	known := 2.5
	available := true
	events := []entities.UsageEvent{
		{ID: 1, APIGroupKey: "key", Model: "model", Timestamp: now, InputTokens: 10, TotalTokens: 10, OutputTokens: 100, LatencyMS: 1000, CostUSD: &known, CostAvailable: &available},
		{ID: 2, APIGroupKey: "key", Model: "model", Timestamp: now, InputTokens: 20, TotalTokens: 20, OutputTokens: 50, LatencyMS: 1000},
	}
	if _, _, _, err := overview.BuildOrdinaryRows(events); err == nil {
		t.Fatal("ordinary rows accepted an unbackfilled fee")
	}
}

func TestOrdinaryRowsKeepSixDimensionGrouping(t *testing.T) {
	cost := 1.0
	available := true
	base := entities.UsageEvent{
		ID: 1, Timestamp: time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC),
		APIGroupKey: "key", Model: "model", AuthIndex: "auth",
		ServiceTier: "tier", ReasoningEffort: "reasoning",
		TotalTokens: 1, CostUSD: &cost, CostAvailable: &available,
	}
	changes := []func(*entities.UsageEvent){
		func(e *entities.UsageEvent) { e.Timestamp = e.Timestamp.Add(time.Hour) },
		func(e *entities.UsageEvent) { e.APIGroupKey = "other" },
		func(e *entities.UsageEvent) { e.Model = "other" },
		func(e *entities.UsageEvent) { e.AuthIndex = "other" },
		func(e *entities.UsageEvent) { e.ServiceTier = "other" },
		func(e *entities.UsageEvent) { e.ReasoningEffort = "other" },
	}
	for i, change := range changes {
		t.Run(string(rune('a'+i)), func(t *testing.T) {
			other := base
			other.ID = 2
			change(&other)
			h, d, _, err := overview.BuildOrdinaryRows([]entities.UsageEvent{base, other})
			wantDaily := 2
			if i == 0 {
				wantDaily = 1
			}
			if err != nil || len(h) != 2 || len(d) != wantDaily {
				t.Fatalf("dimension %d collapsed: h=%d d=%d err=%v", i, len(h), len(d), err)
			}
		})
	}
}

func TestR1StoredRowsRejectUninitializedAndNonFiniteFees(t *testing.T) {
	now := time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)
	for _, event := range []entities.UsageEvent{
		{ID: 1, Model: "model", Timestamp: now},
		{ID: 2, Model: "model", Timestamp: now, CostUSD: func() *float64 { v := math.NaN(); return &v }(), CostAvailable: func() *bool { v := true; return &v }()},
	} {
		if _, _, _, err := overview.BuildStoredRows([]entities.UsageEvent{event}); err == nil {
			t.Fatalf("stored rows accepted invalid event %d", event.ID)
		}
	}
}
