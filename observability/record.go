// Package observability holds the transfer_service-specific pieces that sit on
// top of the shared github.com/msys/go-common/trace module:
//
//   - a per-request mutable Record for the access-log business_code/outcome
//   - bounded-timeout context helpers for DB reads/writes and outbound calls
//   - the allowlist that decides which outbound hosts receive trace headers
//
// The trace IDs themselves live in the request context via the shared module;
// this package never re-implements ID validation or generation.
package observability

import "context"

// recordKey is the context key for the per-request observability record.
type recordKey struct{}

// Record carries the access-log fields that are set by business code (never by
// parsing response bodies). It is stored as a pointer so handlers can mutate the
// same record the middleware reads when it emits the access log line.
type Record struct {
	BusinessCode string
	Outcome      string
}

// WithRecord stores rec in ctx.
func WithRecord(ctx context.Context, rec *Record) context.Context {
	return context.WithValue(ctx, recordKey{}, rec)
}

// FromRecord returns the record stored in ctx, or nil when absent.
func FromRecord(ctx context.Context) *Record {
	if ctx == nil {
		return nil
	}
	if rec, ok := ctx.Value(recordKey{}).(*Record); ok {
		return rec
	}
	return nil
}

// SetBusinessCode records the business code on the request's record. It is a
// no-op when no record is present (for example outside the middleware).
func SetBusinessCode(ctx context.Context, code string) {
	if rec := FromRecord(ctx); rec != nil {
		rec.BusinessCode = code
	}
}

// SetOutcome records the outcome on the request's record.
func SetOutcome(ctx context.Context, outcome string) {
	if rec := FromRecord(ctx); rec != nil {
		rec.Outcome = outcome
	}
}
