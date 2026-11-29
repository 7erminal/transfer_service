package observability

import (
	"context"
	"time"

	beego "github.com/beego/beego/v2/server/web"
)

// Timeout defaults applied when the matching config key is missing or unparsable.
const (
	DefaultDBWriteTimeout = 5 * time.Second
	DefaultDBReadTimeout  = 5 * time.Second
	DefaultOutboundTimeout = 10 * time.Second
)

// durationConfig reads a duration from the Beego app config, falling back to def.
func durationConfig(key string, def time.Duration) time.Duration {
	v, err := beego.AppConfig.String(key)
	if err != nil || v == "" {
		return def
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return def
}

// DBWriteContext returns a context for a database write or transaction. It is
// detached from the request context (via context.WithoutCancel) so a client
// disconnect does not cancel the write, and bounded by a timeout.
func DBWriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), durationConfig("dbWriteTimeout", DefaultDBWriteTimeout))
}

// DBReadContext returns a context for a database read: the request context plus
// a bounded timeout.
func DBReadContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, durationConfig("dbReadTimeout", DefaultDBReadTimeout))
}

// OutboundContext returns a context for an outbound call. It is detached from
// the request context and bounded by a timeout.
func OutboundContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), durationConfig("outboundTimeout", DefaultOutboundTimeout))
}
