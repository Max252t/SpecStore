package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Max252t/SpecStore/internal/service"
)

func TestHealthEndpoints(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		dbErr  error
		status int
		body   string
	}{
		{"liveness", "GET", "/healthz", errors.New("offline"), 200, `{"status":"ok"}`},
		{"ready", "GET", "/readyz", nil, 200, `{"status":"ready"}`},
		{"database unavailable", "GET", "/readyz", errors.New("offline"), 503, `"code":"database_unavailable"`},
		{"unknown route", "GET", "/unknown", nil, 404, `"code":"not_found"`},
		{"wrong method", "POST", "/healthz", nil, 405, `"code":"method_not_allowed"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pings := 0
			router := New(slog.New(slog.NewTextHandler(io.Discard, nil)), func(ctx context.Context) error {
				pings++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("readiness check does not have a deadline")
				}
				return tt.dbErr
			}, service.NewRegistry(nil))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(tt.method, tt.path, nil))
			if response.Code != tt.status || !strings.Contains(response.Body.String(), tt.body) {
				t.Fatalf("got status %d and body %s, want status %d and body containing %s",
					response.Code, response.Body.String(), tt.status, tt.body)
			}
			if (tt.path == "/readyz" && pings != 1) || (tt.path != "/readyz" && pings != 0) {
				t.Errorf("unexpected number of database checks: %d", pings)
			}
		})
	}
}

func TestRequestMetrics(t *testing.T) {
	router := New(slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context) error {
		return nil
	}, service.NewRegistry(nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /metrics returned %d: %s", response.Code, response.Body.String())
	}
	for _, want := range []string{
		`specstore_http_requests_total{method="GET",route="/healthz",status="200"} 1`,
		`specstore_http_request_duration_seconds_count{method="GET",route="/healthz",status="200"} 1`,
	} {
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("missing metric %q", want)
		}
	}
}
