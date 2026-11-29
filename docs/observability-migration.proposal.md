# Observability column migration — PROPOSAL (not applied)

This document is a **proposal only**. It is intentionally placed outside the
`migrations/` directory so Atlas does **not** auto-apply it. Nothing in this
change adds these columns to the ORM models or writes them to the database.

## When to use

Add the columns below **only** when you need to investigate specific rows by the
trace identifiers that were logged for a request (for example, correlating a
support ticket with the exact `X-Request-Id` / `X-Trace-Id` / `X-Session-Id`
that produced a transaction). Do **not** add them as a general-purpose feature.

## Scope

Two tables only:

- `trx_transactions`
- `trx_transaction_details`

## Columns

All three columns are **nullable**, `VARCHAR(64)`, and **logging-only**. They are
never used for authentication, authorization, routing, primary keys, or
idempotency.

| Column | Type | Notes |
| --- | --- | --- |
| `observability_request_id` | `VARCHAR(64) NULL` | The `X-Request-Id`. **Never** name a column `request_id`. |
| `observability_trace_id` | `VARCHAR(64) NULL` | The `X-Trace-Id`. |
| `observability_session_id` | `VARCHAR(64) NULL` | The `X-Session-Id`, if present. |

## Proposed DDL

```sql
ALTER TABLE trx_transactions
    ADD COLUMN observability_request_id VARCHAR(64) NULL,
    ADD COLUMN observability_trace_id   VARCHAR(64) NULL,
    ADD COLUMN observability_session_id VARCHAR(64) NULL;

ALTER TABLE trx_transaction_details
    ADD COLUMN observability_request_id VARCHAR(64) NULL,
    ADD COLUMN observability_trace_id   VARCHAR(64) NULL,
    ADD COLUMN observability_session_id VARCHAR(64) NULL;
```

## Constraints (deliberate)

- **No indexes** on the new columns. They are only queried when investigating a
  specific, known value; an index would add write cost for no benefit.
- **No primary-key, foreign-key, uniqueness, or idempotency changes.**
- **No changes to existing columns or keys.**
- The values are written by a **separate, future change** (populate them from the
  request context at insert/update time). This proposal does not wire the ORM.

## "Created by" vs "last modified by"

The trace identifiers describe the **request that last modified** the row. They
are therefore semantically **"last modified by"**, not **"created by"**:

- On insert, the columns capture the creating request.
- On update (for example a Hubtel callback updating `ResponseCode` /
  `ResponseMessage` / `Status`), the columns are overwritten with the updating
  request's identifiers.

If you need to preserve the **creating** request separately from the **last
modifying** request, add a second set of columns (for example
`observability_created_request_id`) and only set it on insert. That is a larger
change and is explicitly out of scope here.

## Suggested read view

For investigation, a simple view joins the two tables on the trace identifiers:

```sql
CREATE OR REPLACE VIEW v_trx_observability AS
SELECT
    t.transaction_id,
    t.observability_request_id  AS request_id,
    t.observability_trace_id    AS trace_id,
    t.observability_session_id  AS session_id,
    d.trx_transaction_details_id AS details_id,
    d.observability_request_id  AS details_request_id,
    d.observability_trace_id    AS details_trace_id
FROM trx_transactions t
LEFT JOIN trx_transaction_details d
    ON d.transaction_id = t.transaction_id;
```

> The view is optional and provided for convenience only. It is not part of the
> automatically applied migration chain.
