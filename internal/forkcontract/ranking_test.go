package forkcontract_test

import (
	"context"
	"net/http"
	"testing"

	"cpa-usage-keeper/internal/api"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/ranking"
	"cpa-usage-keeper/internal/repository"
	"cpa-usage-keeper/internal/service"
)

// fork-requirement: KEEPER-11
func TestRankingRoutesRemainMountedAndViewerIsReadOnly(t *testing.T) {
	db, _ := database(t)
	must(t, db.Create(&entities.CPAAPIKey{ID: 7, APIKey: "synthetic-viewer-key", DisplayKey: "fixture viewer"}).Error)
	offline := &http.Client{Transport: offlineTransport(func(req *http.Request) (int, string) {
		t.Errorf("ranking route probe must not contact the center: %s", req.URL)
		return http.StatusBadGateway, `{}`
	})}
	center, err := ranking.NewClientWithBaseURL("https://ranking.invalid", offline)
	must(t, err)
	community, err := ranking.NewService(ranking.NewStore(db), ranking.NewAggregator(db), center)
	must(t, err)
	local, err := ranking.NewLocalRankingService(db, ranking.LocalRankingServiceOptions{})
	must(t, err)
	options := api.OptionalProviders{Ranking: community, LocalRanking: local, CPAAPIKeys: service.NewCPAAPIKeyService(db)}
	r := newRouter(t, nil, nil, true, options)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/ranking/status"}, {"POST", "/ranking/join"}, {"POST", "/ranking/sync"},
		{"POST", "/ranking/pause"}, {"POST", "/ranking/resume"}, {"DELETE", "/ranking"},
		{"GET", "/ranking/leaderboards"}, {"GET", "/ranking/leaderboards/metadata"},
		{"GET", "/ranking/local/leaderboards"}, {"PATCH", "/ranking/local/profiles/7"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			// Auth errors distinguish a mounted protected route from a missing
			// one without invoking community writes or the ranking center.
			status(t, r.request(tc.method, tc.path, "", "", true), http.StatusUnauthorized)
			status(t, r.request(tc.method, tc.path, "", r.viewer, true), http.StatusForbidden)
		})
	}
	var communityStatus struct {
		Status string `json:"status"`
	}
	r.json(t, http.MethodGet, "/ranking/status", "", &communityStatus)
	if communityStatus.Status != "disabled" {
		t.Fatalf("unexpected fresh community status: %q", communityStatus.Status)
	}

	const localBoard = "/key-ranking/local/leaderboards?period=today&metric=overall"
	status(t, r.request(http.MethodGet, localBoard, "", r.viewer, true), http.StatusOK)
	status(t, r.request(http.MethodPatch, "/key-ranking/local/profiles/7", "{}", r.viewer, true), http.StatusNotFound)
	withoutLocal := newRouter(t, nil, nil, false, options)
	status(t, withoutLocal.request(http.MethodGet, localBoard, "", withoutLocal.viewer, true), http.StatusNotFound)
	// Invalid query is rejected before contacting the external community center.
	status(t, withoutLocal.request(http.MethodGet, "/key-ranking/leaderboards", "", withoutLocal.viewer, true), http.StatusBadRequest)
}

// fork-requirement: KEEPER-11
func TestRankingDataSurvivesUpstreamRetirementMigration(t *testing.T) {
	db, cfg := database(t)
	must(t, db.Exec(`INSERT INTO cpa_api_keys (id, api_key, local_ranking_avatar_id) VALUES (7, 'fixture-key', 3)`).Error)
	must(t, db.Exec(`INSERT INTO local_ranking_period_stats (period_kind, period_key, api_key_id, request_count, updated_at) VALUES ('day', '2026-10-08', 7, 11, '2026-10-09')`).Error)
	const seedSetting = `INSERT INTO app_settings (setting_key, value, value_type, created_at, updated_at) VALUES (?, ?, 'json', '2026-10-09', '2026-10-09')`
	must(t, db.Exec(seedSetting, "ranking.identity", `{"fixture":"community"}`).Error)
	must(t, db.Exec(seedSetting, "ranking.local.period_state", `{"last_settled_day":"2026-10-08"}`).Error)

	// Simulate an installed database awaiting the retirement migration and
	// any later upgrade than the fixture's published schema date. Backups, if
	// required by the real upgrade chain, are also confined to t.TempDir().
	must(t, db.Exec(`DELETE FROM schema_migrations WHERE version = ? OR SUBSTR(version, 1, 8) > ?`, "20261009_remove_ranking", "20261127").Error)
	must(t, repository.RunDatabaseMigrationsWithBackup(context.Background(), db, db, cfg.BackupDir))

	var applied int
	must(t, db.Raw(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, "20261009_remove_ranking").Row().Scan(&applied))
	if applied != 1 {
		t.Fatal("retirement migration did not run against the populated fixture")
	}
	var requests, avatar int
	must(t, db.Raw(`SELECT request_count FROM local_ranking_period_stats WHERE period_kind = 'day' AND period_key = '2026-10-08' AND api_key_id = 7`).Row().Scan(&requests))
	must(t, db.Raw(`SELECT local_ranking_avatar_id FROM cpa_api_keys WHERE id = 7`).Row().Scan(&avatar))
	if requests != 11 || avatar != 3 {
		t.Fatalf("ranking data changed on upgrade: requests=%d avatar=%d", requests, avatar)
	}
	for key, want := range map[string]string{"ranking.identity": `{"fixture":"community"}`, "ranking.local.period_state": `{"last_settled_day":"2026-10-08"}`} {
		var got string
		if err := db.Raw(`SELECT value FROM app_settings WHERE setting_key = ?`, key).Row().Scan(&got); err != nil || got != want {
			t.Fatalf("ranking setting %s lost on upgrade: value=%q error=%v", key, got, err)
		}
	}
}
