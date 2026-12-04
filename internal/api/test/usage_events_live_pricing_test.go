// fork-requirement: KEEPER-09
package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	api "cpa-usage-keeper/internal/api"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/pricing"
	"cpa-usage-keeper/internal/service"
)

func TestUsageEventsLiveSnapshotMatchesJSONPricingID(t *testing.T) {
	db := openAPITestDatabase(t)
	end := time.Now().UTC().Truncate(time.Hour)
	start := end.Add(-4 * time.Hour)
	const model = "priced-model"
	liveTestInsert(t, db, []entities.UsageEvent{{Timestamp: start.Add(time.Hour), Model: model, InputTokens: 1_000_000, TotalTokens: 1_000_000}})
	snapshot, err := pricing.CompileSnapshot([]pricing.ModelConfig{{
		Pricing: entities.ModelPriceSetting{Model: model, PromptPricePer1M: 2},
	}})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name     string
		model    string
		snapshot *pricing.Snapshot
		rows     int
		hasID    bool
	}{
		{name: "populated", model: model, snapshot: snapshot, rows: 1, hasID: true},
		{name: "empty", model: "no-matches", snapshot: snapshot, rows: 0, hasID: true},
		{name: "without_id", model: model, snapshot: pricing.EmptySnapshot(), rows: 1, hasID: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := service.NewUsageService(db, pricing.NewCatalog(tc.snapshot))
			server := httptest.NewServer(api.NewRouter(nil, nil, provider, nil, api.AuthConfig{}, nil, "", api.OptionalProviders{
				UsageEventsLive: service.NewUsageEventsNotifier(),
			}))
			defer server.Close()
			client := server.Client()
			client.Timeout = 5 * time.Second
			query := "?" + url.Values{
				"range": {"custom"}, "unit": {"hour"}, "start": {start.Format(time.RFC3339)}, "end": {end.Format(time.RFC3339)},
				"cursor_mode": {"true"}, "page_size": {"20"}, "model": {tc.model},
			}.Encode()
			base := server.URL + "/api/v1/usage/events"

			listed, err := client.Get(base + query)
			if err != nil {
				t.Fatal(err)
			}
			defer listed.Body.Close()
			if listed.StatusCode != http.StatusOK {
				t.Fatalf("JSON page status = %d", listed.StatusCode)
			}
			var page map[string]any
			if err := json.NewDecoder(listed.Body).Decode(&page); err != nil {
				t.Fatalf("decode JSON page: %v", err)
			}

			stream, reader := liveTestConnect(t, client, base+"/live"+query, nil)
			defer stream.Body.Close()
			first := readLiveTestFrame(t, reader)
			if first.kind != "snapshot" {
				t.Fatalf("first SSE event = %q; want snapshot", first.kind)
			}
			rows, ok := page["events"].([]any)
			if !ok || len(rows) != tc.rows || page["total_count"] != float64(tc.rows) {
				t.Fatalf("expected %d rows in JSON page, got %+v", tc.rows, page)
			}
			for _, field := range []string{"events", "total_count", "page", "page_size", "total_pages", "has_more"} {
				if !reflect.DeepEqual(first.data[field], page[field]) {
					t.Fatalf("%s differs: SSE=%v JSON=%v", field, first.data[field], page[field])
				}
			}
			jsonID, ok := page["pricing_snapshot_id"].(string)
			if !ok || (jsonID != "") != tc.hasID {
				t.Fatalf("unexpected JSON pricing_snapshot_id = %q", page["pricing_snapshot_id"])
			}
			sseID, present := first.data["pricing_snapshot_id"]
			t.Logf("same query %s: %d rows, JSON pricing_snapshot_id=%q, SSE pricing_snapshot_id=%v (present=%t)", query, len(rows), jsonID, sseID, present)
			if tc.hasID && sseID != jsonID {
				t.Fatalf("SSE page pricing_snapshot_id = %v; want JSON page ID %q", sseID, jsonID)
			}
			if !tc.hasID && present {
				t.Fatalf("SSE snapshot should omit absent pricing_snapshot_id, got %v", sseID)
			}
		})
	}
}
