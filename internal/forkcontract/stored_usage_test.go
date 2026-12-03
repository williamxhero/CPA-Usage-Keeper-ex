package forkcontract_test

import (
	"net/http"
	"testing"
	"time"

	"cpa-usage-keeper/internal/api"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/service"
)

// fork-requirement: KEEPER-09
func TestStoredViewsKeepHistoricalPriceAfterCurrentPriceChange(t *testing.T) {
	db, _ := database(t)
	stored, available := 1.25, true
	at := seedRequest(t, db, entities.UsageEvent{InputTokens: 1_000_000, TotalTokens: 1_000_000, CostUSD: &stored, CostAvailable: &available})
	// The stored overview and comparison endpoints read pre-aggregated fees
	// for full hours. Seed the same facts at that persisted boundary, too.
	unavailable := int64(0)
	must(t, db.Create(&entities.UsageOverviewHourlyStat{BucketStart: at.Truncate(time.Hour), Model: "fixture-model", RequestCount: 1, InputTokens: 1_000_000, TotalTokens: 1_000_000, CostUSD: &stored, UnavailableCostCount: &unavailable}).Error)
	options := api.OptionalProviders{
		StoredUsageEvents:      service.NewStoredUsageEventsService(db),
		StoredUsageOverview:    service.NewStoredUsageOverviewService(db),
		StoredUsageComparisons: service.NewStoredUsageComparisonsService(db),
	}
	for _, rate := range []float64{23, 71} {
		legacyPrice(t, db, rate)
		catalog := catalogFromDB(t, db)
		r := newRouter(t, service.NewUsageService(db, catalog), nil, false, options)
		assertPrice(t, readCurrentEvent(t, r).Cost, rate)
		type storedAmount struct {
			Cost      *float64 `json:"stored_cost_usd"`
			Available *bool    `json:"stored_cost_available"`
		}
		assertStored := func(label string, amount storedAmount) {
			t.Helper()
			if amount.Available == nil || !*amount.Available {
				t.Fatalf("%s: persisted amount unavailable", label)
			}
			assertPrice(t, amount.Cost, 1.25)
		}
		var overview struct {
			Summary storedAmount `json:"summary"`
		}
		r.json(t, http.MethodGet, "/usage/stored/overview"+requestRange, "", &overview)
		assertStored("overview", overview.Summary)
		var comparisons struct {
			Models []struct {
				Label string `json:"label"`
				storedAmount
			} `json:"models"`
		}
		r.json(t, http.MethodGet, "/usage/stored/comparisons"+requestRange, "", &comparisons)
		if len(comparisons.Models) != 1 || comparisons.Models[0].Label != "fixture-model" {
			t.Fatalf("comparisons missed the stored model: %+v", comparisons.Models)
		}
		assertStored("comparisons", comparisons.Models[0].storedAmount)
		for _, path := range []string{"/usage/stored/events" + requestRange, "/usage/stored/events/export" + requestRange + "&format=json"} {
			var result struct {
				Source string `json:"data_source"`
				Events []struct {
					Model   string   `json:"model"`
					Current *float64 `json:"cost_usd"`
					storedAmount
				} `json:"events"`
			}
			r.json(t, http.MethodGet, path, "", &result)
			if result.Source != "usage_events" || len(result.Events) != 1 {
				t.Fatalf("%s: expected one persisted event; got %+v", path, result)
			}
			e := result.Events[0]
			if e.Model != "fixture-model" || e.Current != nil {
				t.Fatalf("%s: not a stored-only valuation: %+v", path, e)
			}
			assertStored(path, e.storedAmount)
		}
	}
	var persisted entities.UsageEvent
	must(t, db.First(&persisted).Error)
	assertPrice(t, persisted.CostUSD, 1.25)
	if persisted.CostAvailable == nil || !*persisted.CostAvailable {
		t.Fatal("stored reads changed the persisted availability flag")
	}
}
