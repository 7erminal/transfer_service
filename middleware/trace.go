// Package middleware contains the transfer_service HTTP middleware that implements
// end-to-end request tracing and the single structured access log line using the
// shared github.com/msys/go-common/trace package.
package middleware

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"transfer_service/observability"

	gctrace "github.com/msys/go-common/trace"
)

// Config controls the tracing middleware.
type Config struct {
	// ServiceName is emitted on every log line (defaults to "transfer_service").
	ServiceName string
	// TrustedProxies are the IP ranges allowed to set X-Forwarded-* headers.
	// Empty means the service is directly internet-facing.
	TrustedProxies []net.IPNet
	// LogFormat is "json" (default) or "text" for the access log line.
	LogFormat string
	// AccessLog writes the access log line. Defaults to os.Stdout.
	AccessLog io.Writer
}

// statusRecorder captures the response status code and body byte count so the
// access log can report them. WriteHeader/Write are only invoked once by net/http.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Middleware wraps an http.Handler with request tracing:
//   - validates/sanitizes the client-supplied IDs (untrusted), generating missing ones
//   - strips internal-only headers and normalizes X-Forwarded-*
//   - injects X-Request-Id / X-Trace-Id on EVERY response, exactly once
//   - recovers panics into the standard 500 envelope (stack only logged)
//   - emits exactly one structured access log line per request at info level
func Middleware(next http.Handler, cfg Config) http.Handler {
	if cfg.ServiceName == "" {
		cfg.ServiceName = "transfer_service"
	}
	if cfg.LogFormat == "" {
		cfg.LogFormat = "json"
	}
	if cfg.AccessLog == nil {
		cfg.AccessLog = os.Stdout
	}
	accessLog := newAccessLogger(cfg.AccessLog, cfg.LogFormat)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// 1. Validate / sanitize client-supplied IDs (untrusted).
		reqID := gctrace.SanitizeHeader(gctrace.HeaderRequestID, r.Header.Get(gctrace.HeaderRequestID))
		if reqID == "" {
			reqID = gctrace.NewID()
		}
		traceID := gctrace.SanitizeHeader(gctrace.HeaderTraceID, r.Header.Get(gctrace.HeaderTraceID))
		if traceID == "" {
			// If X-Trace-Id is missing/invalid, use the request ID.
			traceID = reqID
		}
		sessID := gctrace.SanitizeHeader(gctrace.HeaderSessionID, r.Header.Get(gctrace.HeaderSessionID))
		ids := gctrace.IDs{SessionID: sessID, TraceID: traceID, RequestID: reqID}

		// 2. Per-request state and the business-code record.
		st := &gctrace.State{Attempt: 1, MatchedRoute: r.URL.Path}
		rec := &observability.Record{}
		ctx := observability.WithRecord(gctrace.WithState(gctrace.WithIDs(r.Context(), ids), st), rec)
		r = r.WithContext(ctx)

		// 3. Strip/normalize internal and forwarded headers.
		gctrace.StripInternalHeaders(r, cfg.TrustedProxies)

		// 4. Inject response headers exactly once, before the handler writes.
		gctrace.ApplyToHeader(w.Header(), ids)

		recW := &statusRecorder{ResponseWriter: w}
		log := gctrace.Logger(ctx, cfg.ServiceName)

		defer func() {
			// Panic recovery -> standard 500 (stack only logged, never leaked).
			// If the response already started, only log; do not replace it.
			if recW.status == 0 {
				if gctrace.Recover(ctx, recW, reqID, log) {
					st.Panic = true
				}
			} else if p := recover(); p != nil {
				st.Panic = true
				log.Log(ctx, slog.LevelError, "panic recovered after response started",
					slog.Any("panic", p),
					slog.String("stack", string(debug.Stack())),
				)
			}

			status := recW.status
			if status == 0 {
				status = http.StatusOK
			}
			outcome := rec.Outcome
			if outcome == "" && status == http.StatusNotFound {
				outcome = "unmatched"
			}
			if outcome != rec.Outcome {
				observability.SetOutcome(ctx, outcome)
			}

			emitAccessLog(accessLog, ctx, cfg.ServiceName, r, st, recW, status, start, outcome)
		}()

		next.ServeHTTP(recW, r)
	})
}

// newAccessLogger builds the access-log logger. Its handler is configured at the
// lowest level so the single access line is never filtered out by LOG_LEVEL.
func newAccessLogger(w io.Writer, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelDebug}
	var h slog.Handler
	if strings.ToLower(format) == "text" {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	return slog.New(h)
}

func remoteIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	ip := r.RemoteAddr
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	return ip
}

// emitAccessLog writes the single per-request access line at info level.
func emitAccessLog(l *slog.Logger, ctx context.Context, service string, r *http.Request, st *gctrace.State, rec *statusRecorder, status int, start time.Time, outcome string) {
	ids := gctrace.FromContext(ctx)
	biz := observability.FromRecord(ctx)
	businessCode := ""
	if biz != nil {
		businessCode = biz.BusinessCode
	}
	l.Log(ctx, slog.LevelInfo, "http_request",
		slog.String("service", service),
		slog.String("session_id", ids.SessionID),
		slog.String("trace_id", ids.TraceID),
		slog.String("request_id", ids.RequestID),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.String("matched_route", st.MatchedRoute),
		slog.String("upstream_service", st.UpstreamService),
		slog.Int("upstream_status", st.UpstreamStatus),
		slog.Int64("upstream_duration_ms", st.UpstreamDuration.Milliseconds()),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		slog.Int("bytes", rec.bytes),
		slog.String("remote_ip", remoteIP(r)),
		slog.String("user_agent", r.UserAgent()),
		slog.Int("attempt", st.Attempt),
		slog.Int("status", status),
		slog.String("outcome", outcome),
		slog.String("error_type", st.ErrorType),
		slog.String("business_code", businessCode),
		slog.String("lb_request_id", st.LBRequestID),
		slog.Bool("panic", st.Panic),
	)
}
