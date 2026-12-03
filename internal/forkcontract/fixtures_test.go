// Package forkcontract exercises Keeper's fork-owned contracts outside the implementation directories.
package forkcontract_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cpa-usage-keeper/internal/api"
	"cpa-usage-keeper/internal/auth"
	"cpa-usage-keeper/internal/config"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/pricing"
	"cpa-usage-keeper/internal/repository"
	"cpa-usage-keeper/internal/repository/dto"
	"cpa-usage-keeper/internal/service"
	"gorm.io/gorm"
)

func database(t *testing.T) (*gorm.DB, config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{SQLitePath: filepath.Join(dir, "keeper-fixture.db"), BackupDir: filepath.Join(dir, "backups")}
	db, err := repository.OpenDatabase(cfg)
	must(t, err)
	sqlDB, err := db.DB()
	must(t, err)
	t.Cleanup(func() { must(t, sqlDB.Close()) })
	return db, cfg
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func catalogFromDB(t *testing.T, db *gorm.DB) *pricing.Catalog {
	t.Helper()
	snapshot, err := repository.LoadPricingSnapshot(context.Background(), db)
	must(t, err)
	return pricing.NewCatalog(snapshot)
}

func legacyPrice(t *testing.T, db *gorm.DB, amount float64) {
	t.Helper()
	_, err := repository.UpsertModelPriceSetting(db, dto.ModelPriceSettingInput{Model: "fixture-model", PromptPricePer1M: amount})
	must(t, err)
}

func seedRequest(t *testing.T, db *gorm.DB, event entities.UsageEvent) time.Time {
	t.Helper()
	event.EventKey = "fork-contract-event"
	// Well inside the rolling range, independently of the host timezone.
	event.Timestamp = time.Now().Add(-time.Hour)
	event.Model = "fixture-model"
	event.AuthType, event.AuthIndex = "apikey", "fixture-auth"
	// Preserve the facts a historical writer left behind, rather than running
	// the current ingest valuation while preparing the read-side fixture.
	must(t, db.Create(&event).Error)
	return event.Timestamp
}

const requestRange = "?range=24h"

type sessionRouter struct {
	http.Handler
	admin, viewer string
}

func newRouter(t *testing.T, usage service.UsageProvider, pricing service.PricingProvider, localRanking bool, opt api.OptionalProviders) sessionRouter {
	t.Helper()
	sessions := auth.NewSessionManager(time.Hour)
	admin, _, err := sessions.CreateWithSource(auth.SessionSourceStandard)
	must(t, err)
	viewer, _, err := sessions.CreateAPIKeyViewerWithSource(7, auth.SessionSourceStandard)
	must(t, err)
	cfg := api.AuthConfig{Enabled: true, LoginPassword: "synthetic-password", SessionTTL: time.Hour, APIKeyViewerLocalRankingEnabled: localRanking}
	return sessionRouter{api.NewRouter(nil, nil, usage, pricing, cfg, api.NewAuthHandler(cfg, sessions), "", opt), admin, viewer}
}

func (r sessionRouter) request(method, path, body, token string, intent bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "cpa_usage_keeper_session", Value: token})
	}
	if intent {
		req.Header.Set("X-CPA-Usage-Keeper-Request", "fetch")
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	return res
}

func status(t *testing.T, res *httptest.ResponseRecorder, want int) {
	t.Helper()
	if res.Code != want {
		t.Fatalf("HTTP status = %d, want %d; response: %s", res.Code, want, res.Body)
	}
}

func (r sessionRouter) json(t *testing.T, method, path, body string, out any) {
	t.Helper()
	res := r.request(method, path, body, r.admin, true)
	if res.Code != http.StatusOK {
		t.Fatalf("%s %s: HTTP %d, want 200; response: %s", method, path, res.Code, res.Body)
	}
	must(t, json.Unmarshal(res.Body.Bytes(), out))
}

type offlineTransport func(*http.Request) (int, string)

func (f offlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	code, body := f(req)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
}
