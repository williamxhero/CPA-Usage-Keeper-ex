// fork-requirement: KEEPER-11
package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cpa-usage-keeper/internal/config"
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/ranking"
)

func TestAppViewerLocalRankingFollowsConfiguredAccess(t *testing.T) {
	const board = "/key-ranking/local/leaderboards?period=current_month&metric=request_count"
	const adminBoard = "/ranking/local/leaderboards?period=current_month&metric=request_count"
	for _, tc := range []struct {
		name, flag, auth string
		wantFlag         bool
		wantBoard        int
	}{
		{"default off", "", "true", false, http.StatusNotFound},
		{"explicit off", "false", "true", false, http.StatusNotFound},
		{"enabled for authenticated viewers", "true", "true", true, http.StatusOK},
		{"no viewer route without authentication", "true", "false", false, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := keyViewerRankingConfig(t, tc.flag, tc.auth)
			app := newInitializedApp(t, cfg)
			request := func(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "/keeper/api/v1"+path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-CPA-Usage-Keeper-Request", "fetch")
				for _, cookie := range cookies {
					req.AddCookie(cookie)
				}
				res := httptest.NewRecorder()
				app.Router.ServeHTTP(res, req)
				return res
			}
			checkStatus := func(res *httptest.ResponseRecorder, want int) {
				t.Helper()
				if res.Code != want {
					t.Errorf("HTTP %d, want %d: %s", res.Code, want, res.Body.String())
				}
			}
			if tc.auth == "false" {
				checkStatus(request(http.MethodGet, board, ""), http.StatusNotFound)
				return
			}

			keys := []entities.CPAAPIKey{
				{ID: 42, APIKey: "sk-fixture-viewer-123456", KeyAlias: "Fixture Viewer"},
				{ID: 7, APIKey: "sk-fixture-other-654321", KeyAlias: "Fixture Other"},
			}
			if err := app.DB.Create(&keys).Error; err != nil {
				t.Fatal(err)
			}
			login := func(path, body string) []*http.Cookie {
				t.Helper()
				res := request(http.MethodPost, path, body)
				cookies := res.Result().Cookies()
				if res.Code != http.StatusNoContent || len(cookies) == 0 {
					t.Fatalf("%s did not issue a session cookie: HTTP %d", path, res.Code)
				}
				return cookies
			}
			viewer := login("/auth/api-key-login", `{"apiKey":"sk-fixture-viewer-123456"}`)
			admin := login("/auth/login", `{"password":"fixture-admin"}`)
			sessionRes := request(http.MethodGet, "/auth/session", "", viewer...)
			var session struct {
				Authenticated       bool   `json:"authenticated"`
				Role                string `json:"role"`
				LocalRankingEnabled *bool  `json:"local_ranking_enabled"`
				APIKey              struct {
					ID         string `json:"id"`
					DisplayKey string `json:"display_key"`
					Alias      string `json:"alias"`
				} `json:"api_key"`
			}
			if err := json.Unmarshal(sessionRes.Body.Bytes(), &session); err != nil || sessionRes.Code != http.StatusOK {
				t.Fatalf("invalid session: HTTP %d, %v", sessionRes.Code, err)
			}
			if !session.Authenticated || session.Role != "api_key_viewer" || session.APIKey.ID != "42" || session.APIKey.DisplayKey != "sk-*********123456" || session.APIKey.Alias != "Fixture Viewer" {
				t.Errorf("session did not identify the signed-in key: %s", sessionRes.Body.String())
			}
			if session.LocalRankingEnabled == nil || *session.LocalRankingEnabled != tc.wantFlag {
				t.Errorf("env setting %q did not yield root local_ranking_enabled=%v: %s", tc.flag, tc.wantFlag, sessionRes.Body.String())
			}

			// No valid community query (which would contact the external center).
			checkStatus(request(http.MethodGet, "/key-ranking/leaderboards", "", viewer...), http.StatusBadRequest)
			checkStatus(request(http.MethodPost, "/key-ranking/join", `{}`, viewer...), http.StatusNotFound)
			checkStatus(request(http.MethodPatch, "/key-ranking/local/profiles/42", `{}`, viewer...), http.StatusNotFound)
			checkStatus(request(http.MethodPatch, "/ranking/local/profiles/42", `{}`, viewer...), http.StatusForbidden)
			if !tc.wantFlag {
				checkStatus(request(http.MethodGet, board, "", viewer...), tc.wantBoard)
				checkStatus(request(http.MethodGet, adminBoard, "", admin...), http.StatusOK)
				return
			}
			checkStatus(request(http.MethodGet, board, ""), http.StatusUnauthorized)
			checkStatus(request(http.MethodGet, board, "", admin...), http.StatusForbidden)

			readAdminBoard := func() (*httptest.ResponseRecorder, ranking.Leaderboard) {
				t.Helper()
				res := request(http.MethodGet, adminBoard, "", admin...)
				var data ranking.Leaderboard
				if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil || res.Code != http.StatusOK || data.PeriodKey == "" {
					t.Fatalf("invalid admin board: HTTP %d, %v", res.Code, err)
				}
				return res, data
			}
			_, empty := readAdminBoard()
			stats := []entities.LocalRankingPeriodStat{
				{PeriodKind: "month", PeriodKey: empty.PeriodKey, APIKeyID: 42, RequestCount: 11},
				{PeriodKind: "month", PeriodKey: empty.PeriodKey, APIKeyID: 7, RequestCount: 3},
			}
			if err := app.DB.Create(&stats).Error; err != nil {
				t.Fatal(err)
			}
			want, data := readAdminBoard()
			if len(data.Entries) != 2 || data.Entries[0].ParticipantID != "42" || data.Entries[0].DisplayName != "Fixture Viewer" || data.Entries[0].Value != 11 || data.Entries[1].Value != 3 {
				t.Fatalf("unexpected seeded ranking: %s", want.Body.String())
			}
			got := request(http.MethodGet, board, "", viewer...)
			checkStatus(got, tc.wantBoard)
			if got.Code == http.StatusOK && got.Body.String() != want.Body.String() {
				t.Errorf("viewer and admin read different local ranking data: viewer=%s admin=%s", got.Body.String(), want.Body.String())
			}
			if err := app.DB.Model(&keys[0]).Update("is_deleted", true).Error; err != nil {
				t.Fatal(err)
			}
			checkStatus(request(http.MethodGet, board, "", viewer...), http.StatusUnauthorized)
		})
	}
}

func keyViewerRankingConfig(t *testing.T, flag, authEnabled string) config.Config {
	t.Helper()
	dir := t.TempDir()
	// Load the real configuration without reading a checkout .env or starting any runtime workers.
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"API_KEY_VIEWER_LOCAL_RANKING_ENABLED": flag,
		"WORK_DIR":                             dir, "APP_BASE_PATH": "/keeper", "CPA_BASE_URL": "http://127.0.0.1:1", "CPA_MANAGEMENT_KEY": "fixture-only",
		"AUTH_ENABLED": authEnabled, "LOGIN_PASSWORD": "fixture-admin", "AUTH_OIDC_ENABLED": "false",
		"AUTH_OIDC_ALLOWED_USERS": "", "AUTH_OIDC_ALLOWED_SUBJECTS": "", "TLS_ENABLED": "false", "BACKUP_ENABLED": "false", "LOG_FILE_ENABLED": "false", "TZ": "UTC",
	} {
		t.Setenv(key, value)
	}
	previousLocal := time.Local
	t.Cleanup(func() { time.Local = previousLocal })
	cfg, err := config.Load(config.LoadOptions{EnvFile: envFile})
	if err != nil {
		t.Fatal(err)
	}
	return *cfg
}
