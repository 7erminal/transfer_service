# transfer_service

Beego v2 HTTP service for transfers, backed by a MySQL database and the Hubtel
inter-transfer API. This README covers the request-tracing / observability
support added on top of the existing service.

## Request tracing

The service accepts three client-supplied headers and treats them as
**untrusted**:

| Header | Meaning |
| --- | --- |
| `X-Request-Id` | Request identifier. Generated when missing/invalid. |
| `X-Trace-Id` | Trace identifier. Falls back to the request ID when missing/invalid. |
| `X-Session-Id` | Optional session identifier. Left empty when missing/invalid. |

Values are validated defensively: 8–64 characters of `[A-Za-z0-9_-]`. Any other
value (including control characters / newlines, i.e. header injection) is
**discarded** and never logged in raw form. Requests without the headers
(health checks, direct calls) keep working — a request ID is always generated.

The validated IDs are:

- stored in the **request context** via the shared `go-common/trace` module
  (`WithIDs` / `FromContext`), so they reach controllers, services, DB calls and
  outbound requests;
- mirrored into the Beego input data by the `BeforeRouter` filter;
- echoed back on **every** response as `X-Request-Id` / `X-Trace-Id`
  (`X-Session-Id` when present). The response header is the source of truth.

The lifecycle uses the **outer `RunWithMiddleWares` wrapper** plus a
**`BeforeRouter` filter**. The wrapper:

- sanitizes/generates the IDs and strips internal/forwarded headers;
- injects the response headers exactly once;
- recovers panics into the standard `{"error":{code,message,request_id}}`
  500 envelope (the stack is logged server-side only, never sent to the
  client);
- emits **exactly one** `http_request` access-log line per request at info
  level, including panics and early responses.

Beego's own panic recovery is disabled (`RecoverPanic = false`) and its
`RecoverFunc` is overridden to re-panic so the wrapper owns recovery and
logging. `StopRun` / `ErrAbort` behavior is unchanged. Beego's built-in access
log is disabled (`Log.AccessLogs = false`).

### Error bodies

All existing success / `statusDesc` / `result` bodies are preserved
**byte-for-byte**; no `request_id` is added to them. The `X-Request-Id` response
header is the source of truth. The nested error envelope is used **only** for
panics and brand-new error paths.

### Access log

One structured `http_request` line per request, at info level, **not** filtered
by `LOG_LEVEL`. `business_code` and `outcome` are set by a helper at the point
error responses are built (the log never parses response bodies). Unmatched
routes log `outcome = "unmatched"`.

## Shared trace module

`go-common/` is a **byte-identical, source-pinned copy** of
`github.com/msys/go-common` at commit
`a79a370ee178066e3f5a163ce69f0813cb6b249c` (from
`7erminal/msys_mobilization_gateway`). It is wired in `go.mod` with:

```
require github.com/msys/go-common v0.0.0-00010101000000-000000000000
replace github.com/msys/go-common => ./go-common
```

**Do not edit `go-common/` locally.** `tests/go_common_immutability_test.go`
fails if any copied file changes.

## Logging

All logging is structured `log/slog` (JSON on stdout by default). Legacy
`logs.*` calls are routed through a slog adapter (`gatewaylog`) with no
call-site changes. Configure with:

| Env var | Default | Meaning |
| --- | --- | --- |
| `LOG_LEVEL` | `info` | slog level for application logs (`debug`/`info`/`warn`/`error`). |
| `LOG_FORMAT` | `json` | `json` or `text`. |
| `TRUSTED_PROXIES` | empty | Comma-separated IPs/CIDRs allowed to set `X-Forwarded-*`. |

The identifiers are **logging-only**. PII, tokens, `Authorization` headers,
cookies, request bodies and query-string values are never logged.

## Outbound calls and trace forwarding

Trace headers are forwarded on outbound calls **only** to hosts on the
`INTERNAL_TRACE_HOSTS` allowlist (env var, or the `internalTraceHosts` config
key; comma-separated). Empty means never forward. **Hubtel and any third party
never receive trace headers.**

Outbound host classification:

| Host | Classification | Trace headers forwarded? |
| --- | --- | --- |
| `trnf.hubtel.com` (Hubtel inter-transfers) | External | **No** |

There is currently a single outbound integration (`apiservices.HubtelTransferToAccount`).
Add any future internal service host to `INTERNAL_TRACE_HOSTS` to opt it in.

### Bounded timeouts

- The Hubtel transfer call runs on a **bounded, detached** context
  (`context.WithoutCancel` + timeout), not the request context.
- DB writes/transactions use `context.WithoutCancel(ctx)` + a bounded timeout.
- DB reads use the request context + a bounded timeout.

Timeouts are configurable: `dbWriteTimeout` (default `5s`), `dbReadTimeout`
(default `5s`), `outboundTimeout` (default `10s`).

Retry and idempotency behavior is unchanged.

## `orm.Debug`

`orm.Debug` is **off by default** and is **refused in production**
(`runmode = prod`): enabling it logs raw SQL, including query parameters such as
account numbers. Set `ormDebug = true` (or `ORM_DEBUG=true`) only in
non-production environments. There is no redacted-SQL logger in this change.

## Configuration

Added to `conf/app.conf`:

```
internalTraceHosts =
dbWriteTimeout = 5s
dbReadTimeout = 5s
outboundTimeout = 10s
ormDebug = false
```

## Migration

A standalone, **proposal-only** migration for optional observability columns on
`trx_transactions` and `trx_transaction_details` lives at
`docs/observability-migration.proposal.md`. It is deliberately outside
`migrations/` so it is not auto-applied, adds no indexes or key changes, and is
not wired into the ORM in this change.

## Running the tests

The sandbox used to author this change had no Go toolchain, so the tests were
not executed there. Run them with:

```
go mod tidy
go build ./...
go test ./...
```
