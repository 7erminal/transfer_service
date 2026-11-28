package middleware

import (
	beego "github.com/beego/beego/v2/server/web"
	gctrace "github.com/msys/go-common/trace"
)

// TraceFilter is a Beego BeforeRouter filter. The outer middleware already
// stores the validated IDs in the request context and sets the response headers;
// this filter mirrors them into the Beego input data (for legacy callers) and
// re-applies the response headers so they are present on every matched path.
func TraceFilter(ctx *beego.Context) {
	if ctx == nil || ctx.Request == nil {
		return
	}
	ids := gctrace.FromContext(ctx.Request.Context())
	gctrace.ApplyToHeader(ctx.Response.Header(), ids)
	ctx.Input.SetData("trace_ids", ids)
}
