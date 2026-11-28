package controllers

import (
	"context"

	"transfer_service/observability"
)

// mark records the business code and outcome for the access log. It is called at
// the point an error response is built, so the access log never has to parse a
// response body to determine what happened.
func mark(ctx context.Context, businessCode, outcome string) {
	observability.SetBusinessCode(ctx, businessCode)
	observability.SetOutcome(ctx, outcome)
}
