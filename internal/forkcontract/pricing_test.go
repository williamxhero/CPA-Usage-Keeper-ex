package forkcontract_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"cpa-usage-keeper/internal/api"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/pricingmetadata"
	"cpa-usage-keeper/internal/repository"
	"cpa-usage-keeper/internal/service"
	"gorm.io/gorm"
)

const matrixBatch = "/pricing/credential-model-matrix/batch"
const matrixAlias = "/pricing/credentials/matrix"
const fixtureTariff = `{"subject_id":"fixture-subject","canonical_model_id":"fixture-model","pricing_style":"openai","prompt_price_per_1m":2,"completion_price_per_1m":3,"cache_read_price_per_1m":5,"cache_write_price_per_1m":7}`
const officialTariff = `{"canonical_model_id":"fixture-model","pricing_style":"openai","prompt_price_per_1m":11,"completion_price_per_1m":13,"cache_read_price_per_1m":17,"cache_write_price_per_1m":19}`

func seedSubject(t *testing.T, db *gorm.DB) {
	t.Helper()
	must(t, db.Create(&entities.CredentialPricingSubject{ID: "fixture-subject", AuthType: entities.UsageIdentityAuthTypeAIProvider, AuthTypeName: "apikey", Identity: "fixture-auth"}).Error)
}

func pricingRouter(t *testing.T, db *gorm.DB) sessionRouter {
	t.Helper()
	catalog := catalogFromDB(t, db)
	return newRouter(t, service.NewUsageService(db, catalog), service.NewPricingService(db, catalog), false, api.OptionalProviders{})
}

func writePrice(t *testing.T, r sessionRouter, path, body string) {
	t.Helper()
	r.json(t, http.MethodPut, path, body, &json.RawMessage{})
}

type currentEvent struct {
	Cost      *float64 `json:"cost_usd"`
	Available *bool    `json:"cost_available"`
	Dual      struct {
		Configured estimate `json:"configured"`
		Reference  estimate `json:"reference"`
	} `json:"dual_costs"`
}

type estimate struct {
	Total  *float64 `json:"total_cost_usd"`
	Input  float64  `json:"uncached_input_cost_usd"`
	Output float64  `json:"output_cost_usd"`
	Read   float64  `json:"cache_read_cost_usd"`
	Write  float64  `json:"cache_write_cost_usd"`
	Status string   `json:"status"`
}

func readCurrentEvent(t *testing.T, r sessionRouter) currentEvent {
	t.Helper()
	var page struct {
		Events []currentEvent `json:"events"`
	}
	r.json(t, http.MethodGet, "/usage/events"+requestRange, "", &page)
	if len(page.Events) != 1 {
		t.Fatalf("wanted one current usage event, got %d", len(page.Events))
	}
	return page.Events[0]
}

func assertPrice(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("USD amount missing, want %g", want)
	}
	if *got != want {
		t.Fatalf("USD amount = %g, want %g", *got, want)
	}
}

// fork-requirement: KEEPER-01
func TestStrictPricingSurvivesAnEmptyCatalogAfterAdoption(t *testing.T) {
	db, _ := database(t)
	legacyPrice(t, db, 23)
	seedRequest(t, db, entities.UsageEvent{InputTokens: 1_000_000, TotalTokens: 1_000_000})
	compatibility := readCurrentEvent(t, pricingRouter(t, db))
	assertPrice(t, compatibility.Cost, 23)
	if compatibility.Available == nil || !*compatibility.Available {
		t.Fatal("unadopted database no longer honors the legacy price")
	}

	must(t, repository.ActivateStrictPricing(db))
	// Reconstruct the service and catalog from the persistent adoption marker.
	adopted := readCurrentEvent(t, pricingRouter(t, db))
	if adopted.Available == nil || *adopted.Available || adopted.Dual.Configured.Total != nil || adopted.Dual.Configured.Status != "unavailable" {
		t.Fatalf("empty strict catalog resurrected legacy pricing: %+v", adopted.Dual.Configured)
	}

	seedSubject(t, db)
	r := pricingRouter(t, db)
	writePrice(t, r, "/pricing/official", officialTariff)
	assertPrice(t, readCurrentEvent(t, r).Cost, 11)
	writePrice(t, r, matrixBatch, `{"cells":[`+fixtureTariff+`]}`)
	assertPrice(t, readCurrentEvent(t, r).Cost, 2)
}

// fork-requirement: KEEPER-02
func TestMatrixAliasReadsTheAtomicFourPriceBatch(t *testing.T) {
	db, _ := database(t)
	seedSubject(t, db)
	r := pricingRouter(t, db)
	writePrice(t, r, matrixBatch, `{"cells":[`+fixtureTariff+`]}`)

	// A valid clear followed by a tariff with a missing segment must not
	// publish even the first operation. Read through the other public route.
	badBatch := `{"cells":[{"subject_id":"fixture-subject","canonical_model_id":"fixture-model","clear":true},{"subject_id":"fixture-subject","canonical_model_id":"fixture-other","prompt_price_per_1m":12}]}`
	status(t, r.request(http.MethodPut, matrixBatch, badBatch, r.admin, true), http.StatusBadRequest)
	var page struct {
		Cells []struct {
			Subject string   `json:"subject_id"`
			Model   string   `json:"canonical_model_id"`
			Covered bool     `json:"covered"`
			Prompt  *float64 `json:"prompt_price_per_1m"`
			Output  *float64 `json:"completion_price_per_1m"`
			Read    *float64 `json:"cache_read_price_per_1m"`
			Write   *float64 `json:"cache_write_price_per_1m"`
		} `json:"cells"`
	}
	// Read from a new catalog, so a cached result cannot mask a partial write.
	r = pricingRouter(t, db)
	r.json(t, http.MethodGet, matrixAlias, "", &page)
	if len(page.Cells) != 1 || page.Cells[0].Subject != "fixture-subject" || page.Cells[0].Model != "fixture-model" || !page.Cells[0].Covered {
		t.Fatalf("matrix alias lost or added covered cells after a rejected batch: %+v", page.Cells)
	}
	cell := page.Cells[0]
	assertPrice(t, cell.Prompt, 2)
	assertPrice(t, cell.Output, 3)
	assertPrice(t, cell.Read, 5)
	assertPrice(t, cell.Write, 7)
}

// fork-requirement: KEEPER-03
func TestOfficialRefreshPreviewPublishesOnlyOnCommit(t *testing.T) {
	db, _ := database(t)
	catalog := catalogFromDB(t, db)
	httpClient := &http.Client{Transport: offlineTransport(func(req *http.Request) (int, string) {
		if req.URL.String() != "https://openrouter.ai/api/v1/models" {
			t.Errorf("unexpected metadata request: %s", req.URL)
			return http.StatusBadGateway, `{}`
		}
		return http.StatusOK, `{"data":[{"id":"fixture-model","pricing":{"prompt":"0.000001","completion":"0.000002"}},{"id":"fixture-fallback","pricing":{"prompt":"0.000003","completion":"0.000004"}}]}`
	})}
	provider := service.NewPricingServiceWithMetadataClient(db, catalog, pricingmetadata.NewClient(httpClient))
	r := newRouter(t, nil, provider, false, api.OptionalProviders{})
	writePrice(t, r, "/pricing/official", officialTariff)
	var preview struct {
		ID string `json:"preview_id"`
	}
	r.json(t, http.MethodGet, "/pricing/official/refresh/preview?source=openrouter", "", &preview)
	if preview.ID == "" {
		t.Fatal("preview did not issue a commit ID")
	}

	readCatalog := func() map[string]float64 {
		t.Helper()
		var result struct {
			Pricing []struct {
				Model string   `json:"canonical_model_id"`
				Rate  *float64 `json:"prompt_price_per_1m"`
			} `json:"pricing"`
		}
		pricingRouter(t, db).json(t, http.MethodGet, "/pricing/official", "", &result)
		prices := make(map[string]float64)
		for _, row := range result.Pricing {
			if row.Rate == nil {
				t.Fatalf("official price %q has no prompt rate", row.Model)
			}
			prices[row.Model] = *row.Rate
		}
		return prices
	}
	if before := readCatalog(); len(before) != 1 || before["fixture-model"] != 11 {
		t.Fatalf("preview changed persisted catalog: %v", before)
	}
	r.json(t, http.MethodPost, "/pricing/official/refresh/commit", fmt.Sprintf(`{"preview_id":%q}`, preview.ID), &json.RawMessage{})
	if after := readCatalog(); len(after) != 2 || after["fixture-model"] != 11 || after["fixture-fallback"] != 3 {
		t.Fatalf("commit did not protect the existing price and add only the fallback: %v", after)
	}
}

// fork-requirement: KEEPER-04
func TestRetiredPricingWritesCannotChangeLegacyReadback(t *testing.T) {
	db, _ := database(t)
	legacyPrice(t, db, 23)
	r := pricingRouter(t, db)
	const retiredBody = `{"code":"pricing_feature_removed","error":"pricing_feature_removed"}`
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "/pricing/fixture-model", `{"prompt_price_per_1m":99,"completion_price_per_1m":8}`},
		{http.MethodDelete, "/pricing?model=fixture-model", ""},
		{http.MethodGet, "/pricing/sync/preview?source=invalid", ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			status(t, r.request(tc.method, tc.path, tc.body, "", true), http.StatusUnauthorized)
			status(t, r.request(tc.method, tc.path, tc.body, r.viewer, true), http.StatusForbidden)
			res := r.request(tc.method, tc.path, tc.body, r.admin, true)
			status(t, res, http.StatusGone)
			if res.Body.String() != retiredBody {
				t.Fatalf("retired response = %s", res.Body)
			}
		})
	}
	var catalog struct {
		Pricing []struct {
			Model string   `json:"model"`
			Rate  *float64 `json:"prompt_price_per_1m"`
		} `json:"pricing"`
	}
	pricingRouter(t, db).json(t, http.MethodGet, "/pricing", "", &catalog)
	if len(catalog.Pricing) != 1 || catalog.Pricing[0].Model != "fixture-model" {
		t.Fatalf("retired APIs changed legacy readback: %+v", catalog.Pricing)
	}
	assertPrice(t, catalog.Pricing[0].Rate, 23)
}

// fork-requirement: KEEPER-06
func TestRequestJSONShowsIndependentFourBucketEstimates(t *testing.T) {
	db, _ := database(t)
	seedSubject(t, db)
	seedRequest(t, db, entities.UsageEvent{InputTokens: 3_000_000, OutputTokens: 1_000_000, CacheReadTokens: 1_000_000, CacheCreationTokens: 1_000_000, TotalTokens: 4_000_000})
	r := pricingRouter(t, db)
	writePrice(t, r, "/pricing/official", officialTariff)
	writePrice(t, r, matrixBatch, `{"cells":[`+fixtureTariff+`]}`)
	got := readCurrentEvent(t, r)
	assertPrice(t, got.Dual.Configured.Total, 17)
	assertPrice(t, got.Dual.Reference.Total, 60)
	for _, tc := range []struct {
		estimate
		buckets [4]float64
	}{
		{got.Dual.Configured, [4]float64{2, 3, 5, 7}},
		{got.Dual.Reference, [4]float64{11, 13, 17, 19}},
	} {
		if tc.Status != "complete" || [4]float64{tc.Input, tc.Output, tc.Read, tc.Write} != tc.buckets {
			t.Fatalf("estimate = %+v, want complete input/output/read/write %v", tc.estimate, tc.buckets)
		}
	}
}
