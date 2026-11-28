package observability

import (
	"context"
	"os"
	"strings"

	beego "github.com/beego/beego/v2/server/web"
	gctrace "github.com/msys/go-common/trace"
)

// splitHosts splits a comma-separated host list, trimming blanks.
func splitHosts(s string) []string {
	var out []string
	for _, h := range strings.Split(s, ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// InternalTraceHosts returns the allowlist of internal hosts that are permitted
// to receive the trace headers on outbound calls. The value is a comma-separated
// list of host names or host:port entries (for example
// "internal-api,10.0.0.5:8080"). The INTERNAL_TRACE_HOSTS environment variable
// takes precedence over the "internalTraceHosts" app config key. An empty list
// means no outbound call receives trace headers.
func InternalTraceHosts() []string {
	if v := os.Getenv("INTERNAL_TRACE_HOSTS"); v != "" {
		return splitHosts(v)
	}
	v, err := beego.AppConfig.String("internalTraceHosts")
	if err != nil || v == "" {
		return nil
	}
	return splitHosts(v)
}

// ShouldForwardTrace reports whether trace headers may be sent to host. The host
// must exactly match an entry on the internal allowlist.
func ShouldForwardTrace(host string) bool {
	if host == "" {
		return false
	}
	for _, allowed := range InternalTraceHosts() {
		if allowed == host {
			return true
		}
	}
	return false
}

// ForwardTraceIDs attaches the request's trace headers to an outbound header
// map, but only when host is on the internal allowlist. Third parties (such as
// Hubtel) never receive trace headers, even when the request carries them.
func ForwardTraceIDs(h map[string]string, ctx context.Context, host string) {
	if h == nil || !ShouldForwardTrace(host) {
		return
	}
	gctrace.ApplyToRequest(h, gctrace.FromContext(ctx))
}
