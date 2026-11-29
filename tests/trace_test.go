package test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	beego "github.com/beego/beego/v2/server/web"
	gctrace "github.com/msys/go-common/trace"

	"transfer_service/middleware"
	"transfer_service/observability"
)

// accessLines parses the structured access-log lines written to buf.
func accessLines(buf *bytes.Buffer) []map[string]interface{} {
	var out []map[string]interface{}
	for _, line := range strings.Split(buf.String(), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, `"msg":"http_request"`) {
			continue
		}
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(line), &m); err == nil {
			out = append(out, m)
		}
	}
	return out
}

// wrapMiddleware wraps a handler with the tracing middleware, writing access
// logs to buf.
func wrapMiddleware(inner http.Handler, buf *bytes.Buffer) http.Handler {
	return middleware.Middleware(inner, middleware.Config{
		ServiceName: "transfer_service",
		AccessLog:   buf,
	})
}

func TestMiddlewareHeaderHandling(t *testing.T) {
	cases := []struct {
		name       string
		headers    map[string]string
		checkTrace func(t *testing.T, reqID, traceID string)
	}{
		{
			name: "valid headers preserved",
			headers: map[string]string{
				gctrace.HeaderRequestID: "req-12345678",
				gctrace.HeaderTraceID:   "trace-12345678",
				gctrace.HeaderSessionID: "sess-12345678",
			},
			checkTrace: func(t *testing.T, reqID, traceID string) {
				if reqID != "req-12345678" {
					t.Errorf("request id = %q, want req-12345678", reqID)
				}
				if traceID != "trace-12345678" {
					t.Errorf("trace id = %q, want trace-12345678", traceID)
				}
			},
		},
		{
			name:   "missing request id generated, trace falls back to request id",
			headers: map[string]string{},
			checkTrace: func(t *testing.T, reqID, traceID string) {
				if !gctrace.IsValidID(reqID) {
					t.Errorf("generated request id %q is not valid", reqID)
				}
				if traceID != reqID {
					t.Errorf("trace id %q != request id %q when X-Trace-Id missing", traceID, reqID)
				}
			},
		},
		{
			name: "invalid request id discarded and regenerated",
			headers: map[string]string{
				gctrace.HeaderRequestID: "bad header!",
			},
			checkTrace: func(t *testing.T, reqID, traceID string) {
				if reqID == "bad header!" {
					t.Error("invalid request id was not discarded")
				}
				if !gctrace.IsValidID(reqID) {
					t.Errorf("regenerated request id %q is not valid", reqID)
				}
			},
		},
		{
			name: "header injection with newline discarded",
			headers: map[string]string{
				gctrace.HeaderRequestID: "abc\ndef",
			},
			checkTrace: func(t *testing.T, reqID, traceID string) {
				if strings.ContainsAny(reqID, "\r\n") {
					t.Errorf("request id %q contains a control character", reqID)
				}
				if !gctrace.IsValidID(reqID) {
					t.Errorf("regenerated request id %q is not valid", reqID)
				}
			},
		},
		{
			name: "over-long header discarded",
			headers: map[string]string{
				gctrace.HeaderRequestID: strings.Repeat("a", 65),
			},
			checkTrace: func(t *testing.T, reqID, traceID string) {
				if reqID == strings.Repeat("a", 65) {
					t.Error("over-long request id was not discarded")
				}
				if !gctrace.IsValidID(reqID) {
					t.Errorf("regenerated request id %q is not valid", reqID)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			h := wrapMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}), &buf)

			req := httptest.NewRequest(http.MethodGet, "/v1/object", nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			reqID := w.Header().Get(gctrace.HeaderRequestID)
			traceID := w.Header().Get(gctrace.HeaderTraceID)
			if reqID == "" {
				t.Fatal("response missing X-Request-Id")
			}
			if traceID == "" {
				t.Fatal("response missing X-Trace-Id")
			}
			tc.checkTrace(t, reqID, traceID)

			lines := accessLines(&buf)
			if len(lines) != 1 {
				t.Fatalf("got %d access log lines, want exactly 1", len(lines))
			}
		})
	}
}

func TestMiddlewarePanicReturnsStandardEnvelope(t *testing.T) {
	var buf bytes.Buffer
	h := wrapMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom-secret")
	}), &buf)

	req := httptest.NewRequest(http.MethodGet, "/v1/object", nil)
	req.Header.Set(gctrace.HeaderRequestID, "req-12345678")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "boom-secret") {
		t.Error("panic value leaked to the client body")
	}
	if strings.Contains(body, "goroutine") {
		t.Error("stack trace leaked to the client body")
	}
	var env struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("body is not the standard error envelope: %v (%s)", err, body)
	}
	if env.Error.RequestID != "req-12345678" {
		t.Errorf("envelope request_id = %q, want req-12345678", env.Error.RequestID)
	}

	lines := accessLines(&buf)
	if len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
	if lines[0]["panic"] != true {
		t.Errorf("access log panic field = %v, want true", lines[0]["panic"])
	}
}

func TestMiddlewarePanicAfterResponseStartedIsOnlyLogged(t *testing.T) {
	var buf bytes.Buffer
	h := wrapMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("already-sent"))
		panic("late-boom")
	}), &buf)

	req := httptest.NewRequest(http.MethodGet, "/v1/object", nil)
	req.Header.Set(gctrace.HeaderRequestID, "req-12345678")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (response must not be replaced)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "already-sent") {
		t.Errorf("response body was replaced: %q", w.Body.String())
	}
	lines := accessLines(&buf)
	if len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
	if lines[0]["panic"] != true {
		t.Errorf("access log panic field = %v, want true", lines[0]["panic"])
	}
}

func TestBeegoRouteSuccessSetsHeadersAndSingleAccessLog(t *testing.T) {
	var buf bytes.Buffer
	h := wrapMiddleware(beego.BeeApp.Handlers, &buf)

	req := httptest.NewRequest(http.MethodGet, "/v1/object", nil)
	req.Header.Set(gctrace.HeaderRequestID, "req-12345678")
	req.Header.Set(gctrace.HeaderTraceID, "trace-12345678")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get(gctrace.HeaderRequestID); got != "req-12345678" {
		t.Errorf("X-Request-Id = %q, want req-12345678", got)
	}
	if got := w.Header().Get(gctrace.HeaderTraceID); got != "trace-12345678" {
		t.Errorf("X-Trace-Id = %q, want trace-12345678", got)
	}
	if lines := accessLines(&buf); len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
}

func TestBeegoUnmatchedRouteLogsUnmatched(t *testing.T) {
	var buf bytes.Buffer
	h := wrapMiddleware(beego.BeeApp.Handlers, &buf)

	req := httptest.NewRequest(http.MethodGet, "/v1/no-such-route", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	lines := accessLines(&buf)
	if len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
	if lines[0]["outcome"] != "unmatched" {
		t.Errorf("outcome = %v, want unmatched", lines[0]["outcome"])
	}
}

func TestBeegoOptionsPreflightEmitsSingleAccessLog(t *testing.T) {
	var buf bytes.Buffer
	h := wrapMiddleware(beego.BeeApp.Handlers, &buf)

	req := httptest.NewRequest(http.MethodOptions, "/v1/transfer", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if lines := accessLines(&buf); len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
}

func TestAccessLogDoesNotLeakRequestBody(t *testing.T) {
	const sentinel = "SUPERSECRET-ACCOUNT-9999"
	var buf bytes.Buffer
	h := wrapMiddleware(beego.BeeApp.Handlers, &buf)

	body := strings.NewReader(`{"serviceCode":"x","senderAccountNumber":"` + sentinel + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/transfer", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(gctrace.HeaderRequestID, "req-12345678")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if strings.Contains(buf.String(), sentinel) {
		t.Error("access log leaked request body content")
	}
	if lines := accessLines(&buf); len(lines) != 1 {
		t.Fatalf("got %d access log lines, want exactly 1", len(lines))
	}
}

func TestOutboundTraceForwardingAllowlist(t *testing.T) {
	// INTERNAL_TRACE_HOSTS env var takes precedence; restore afterwards.
	old, had := os.LookupEnv("INTERNAL_TRACE_HOSTS")
	defer func() {
		if had {
			os.Setenv("INTERNAL_TRACE_HOSTS", old)
		} else {
			os.Unsetenv("INTERNAL_TRACE_HOSTS")
		}
	}()
	os.Setenv("INTERNAL_TRACE_HOSTS", "internal-api,10.0.0.5:8080")

	ids := gctrace.IDs{SessionID: "sess-12345678", TraceID: "trace-12345678", RequestID: "req-12345678"}
	ctx := gctrace.WithIDs(context.Background(), ids)

	if !observability.ShouldForwardTrace("internal-api") {
		t.Error("internal-api should be on the allowlist")
	}
	if !observability.ShouldForwardTrace("10.0.0.5:8080") {
		t.Error("10.0.0.5:8080 should be on the allowlist")
	}
	if observability.ShouldForwardTrace("trnf.hubtel.com") {
		t.Error("Hubtel must never be on the internal allowlist")
	}

	internal := map[string]string{}
	observability.ForwardTraceIDs(internal, ctx, "internal-api")
	if internal[gctrace.HeaderRequestID] != "req-12345678" ||
		internal[gctrace.HeaderTraceID] != "trace-12345678" ||
		internal[gctrace.HeaderSessionID] != "sess-12345678" {
		t.Errorf("trace headers not forwarded to internal host: %v", internal)
	}

	external := map[string]string{}
	observability.ForwardTraceIDs(external, ctx, "trnf.hubtel.com")
	if len(external) != 0 {
		t.Errorf("trace headers leaked to external host: %v", external)
	}
}
