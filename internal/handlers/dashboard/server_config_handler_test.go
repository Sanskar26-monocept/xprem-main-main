package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func getServerConfig(t *testing.T, h *ServerConfigHandler) (string, ServerConfigResponse) {
	t.Helper()
	recorder := httptest.NewRecorder()
	h.GetServerConfigHandler(recorder, httptest.NewRequest(http.MethodGet, "/api/settings/server", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var response ServerConfigResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	return recorder.Body.String(), response
}

func findItem(response ServerConfigResponse, env string) *ConfigItem {
	for _, section := range response.Sections {
		for _, group := range section.Groups {
			for i := range group.Items {
				if group.Items[i].Env == env {
					return &group.Items[i]
				}
			}
		}
	}
	return nil
}

func hasRecommendation(response ServerConfigResponse, id string) bool {
	for _, rec := range response.Recommendations {
		if rec.ID == id {
			return true
		}
	}
	return false
}

func TestServerConfigNeverReturnsSecrets(t *testing.T) {
	secrets := map[string]string{
		"JWT_SECRET":            "jwt-secret-value-that-must-not-leak-0123456789",
		"ADMIN_PASSWORD":        "admin-password-value-that-must-not-leak",
		"AWS_ACCESS_KEY_ID":     "AKIASHOULDNOTLEAK",
		"AWS_SECRET_ACCESS_KEY": "aws-secret-value-that-must-not-leak",
		"REDIS_PASSWORD":        "redis-password-value-that-must-not-leak",
	}
	for key, value := range secrets {
		t.Setenv(key, value)
	}
	t.Setenv("STORAGE_MODE", "s3")
	t.Setenv("S3_BUCKET_NAME", "updates-bucket")
	t.Setenv("CACHE_MODE", "redis")

	body, response := getServerConfig(t, NewServerConfigHandler(nil, HealthProbes{}))

	for key, value := range secrets {
		require.NotContains(t, body, value, "%s leaked into the settings response", key)
	}
	jwt := findItem(response, "JWT_SECRET")
	require.NotNil(t, jwt)
	require.Equal(t, "secret", jwt.Kind)
	require.Equal(t, "Configured", jwt.Value)
	require.Equal(t, "updates-bucket", findItem(response, "S3_BUCKET_NAME").Value)
}

func TestServerConfigRecommendations(t *testing.T) {
	t.Setenv("BASE_URL", "http://203.0.113.10:3000")
	t.Setenv("JWT_SECRET", "short")
	t.Setenv("STORAGE_MODE", "local")

	_, response := getServerConfig(t, NewServerConfigHandler(nil, HealthProbes{}))

	require.True(t, hasRecommendation(response, "base-url-http"))
	require.True(t, hasRecommendation(response, "local-storage"))
	require.True(t, hasRecommendation(response, "short-jwt-secret"))
	// Warnings lead, so the page can show the most pressing first.
	seenInfo := false
	for _, rec := range response.Recommendations {
		if rec.Severity == "info" {
			seenInfo = true
		} else {
			require.False(t, seenInfo, "warning %q listed after an info", rec.ID)
		}
	}

	t.Setenv("BASE_URL", "https://ota.example.com")
	t.Setenv("JWT_SECRET", strings.Repeat("x", 48))
	_, response = getServerConfig(t, NewServerConfigHandler(nil, HealthProbes{}))
	require.False(t, hasRecommendation(response, "base-url-http"))
	require.False(t, hasRecommendation(response, "short-jwt-secret"))
}

func TestServerHealthReportsEachProbe(t *testing.T) {
	t.Setenv("STORAGE_MODE", "local")
	t.Setenv("LOCAL_BUCKET_BASE_PATH", t.TempDir())
	h := NewServerConfigHandler(nil, HealthProbes{
		Database: func(context.Context) error { return nil },
		TelemetryStore: func(context.Context) error {
			return errors.New("connection refused")
		},
	})

	recorder := httptest.NewRecorder()
	h.GetHealthHandler(recorder, httptest.NewRequest(http.MethodGet, "/api/settings/health", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var response HealthResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))

	statuses := map[string]HealthCheck{}
	for _, check := range response.Checks {
		statuses[check.ID] = check
	}
	require.Equal(t, "ok", statuses["database"].Status)
	require.Equal(t, "ok", statuses["cache"].Status)
	require.Equal(t, "ok", statuses["storage"].Status)
	require.Equal(t, "failing", statuses["telemetry"].Status)
	require.Equal(t, "connection refused", statuses["telemetry"].Detail)

	h = NewServerConfigHandler(nil, HealthProbes{})
	recorder = httptest.NewRecorder()
	h.GetHealthHandler(recorder, httptest.NewRequest(http.MethodGet, "/api/settings/health", nil))
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	for _, check := range response.Checks {
		if check.ID == "database" || check.ID == "telemetry" {
			require.Equal(t, "not_configured", check.Status)
		}
	}
}
