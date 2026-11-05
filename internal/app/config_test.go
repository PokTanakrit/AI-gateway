package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestKeyIsOnlyRequiredSetting(t *testing.T) {
	c, err := loadConfig(func(k string) string {
		if k == "OPENAI_API_KEY" {
			return "test"
		}
		return ""
	})
	if err != nil || c.Attempts != 3 || c.ModelTimeout <= 0 || c.OpenAIModel == "" {
		t.Fatal(c, err)
	}
	if _, err := loadConfig(func(string) string { return "" }); err == nil {
		t.Fatal("missing key accepted")
	}
	for _, key := range []string{"MODEL_TIMEOUT", "DEPENDENCY_MAX_ATTEMPTS"} {
		_, err = loadConfig(func(k string) string {
			if k == "OPENAI_API_KEY" {
				return "test"
			}
			if k == key {
				return "-1"
			}
			return ""
		})
		if err == nil {
			t.Fatalf("invalid %s accepted", key)
		}
	}
}

func TestGatewayStartsAndStopsWithoutExternalDependencies(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := Config{Address: "127.0.0.1:0", OpenAIKey: "test", OpenAIModel: "test", Attempts: 1, ModelTimeout: time.Second}
	if err := Run(ctx, c, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayHealthAndRemovedLegacyRoutes(t *testing.T) {
	h, err := Handler(Config{OpenAIKey: "test", OpenAIModel: "test", Attempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/health/live", "/health/ready", "/api/v1/customers/demo/history", "/api/v1/knowledge/search"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		want := http.StatusNotFound
		if path == "/health/live" || path == "/health/ready" {
			want = http.StatusOK
		}
		if w.Code != want {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}
