package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hopon-identity-service/internal/platform/observability"
)

func TestRequestLoggingMetadataAndRedaction(t *testing.T) {
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for _, tc := range []struct {
		status int
		level  string
	}{{200, "INFO"}, {401, "WARN"}, {500, "ERROR"}} {
		buffer.Reset()
		var contextID string
		handler := RequestLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			contextID = observability.RequestID(r.Context())
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("private-response-proof"))
		}))
		req := httptest.NewRequest("POST", "/internal/auth/otp/verify?otp_code=private-query-code", strings.NewReader("private-body-code"))
		req.Header.Set("Authorization", "Bearer private-access-token")
		req.Header.Set("X-HopOn-Internal-Token", "private-internal-token")
		req.Header.Set("X-Request-ID", "spoofed-id")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.status || contextID == "" || contextID != res.Header().Get("X-Request-ID") || contextID == "spoofed-id" {
			t.Fatal("request ID/status not preserved")
		}
		if strings.Contains(buffer.String(), "private-") {
			t.Fatal("request/response secret leaked")
		}
		lines := strings.Split(strings.TrimSpace(buffer.String()), "\n")
		if len(lines) != 2 {
			t.Fatal("missing start/completion logs")
		}
		var value map[string]any
		if json.Unmarshal([]byte(lines[1]), &value) != nil {
			t.Fatal("invalid completion log")
		}
		if value["status"] != float64(tc.status) || value["level"] != tc.level || value["request_id"] != contextID || value["path"] != "/internal/auth/otp/verify" || value["duration_ms"] == nil {
			t.Fatal("incorrect endpoint log metadata")
		}
	}
}

func TestRequestLoggingPreservesPanicsWithoutLoggingTheirContents(t *testing.T) {
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	defer slog.SetDefault(previous)
	handler := RequestLogging(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private-panic-detail") }))
	func() {
		defer func() {
			if recover() != "private-panic-detail" {
				t.Error("middleware swallowed or changed panic")
			}
		}()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/test", nil))
	}()
	if strings.Contains(buffer.String(), "private-panic-detail") || !strings.Contains(buffer.String(), `"panicked":true`) {
		t.Fatal("unsafe or missing panic log")
	}
}
