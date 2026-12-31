package pg

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"movienight/server/internal/telemetry"
)

// tracer draws each statement, and each batch, into the timeline it belongs
// to (internal/telemetry). Outside one it does nothing.
type tracer struct{}

// stepKey holds a statement's step from its start to its end.
type stepKey struct{}

func (tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return begin(ctx, d.SQL)
}

func (tracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	end(ctx, d.Err)
}

// A batch is one statement many times over (sqlc's :batchexec): one step.
func (tracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	if d.Batch == nil || len(d.Batch.QueuedQueries) == 0 {
		return ctx
	}
	return begin(ctx, d.Batch.QueuedQueries[0].SQL)
}

func (tracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

func (tracer) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchEndData) {
	end(ctx, d.Err)
}

func begin(ctx context.Context, sql string) context.Context {
	if !telemetry.On(ctx) {
		return ctx
	}
	_, step := telemetry.Step(ctx, queryName(sql))
	step.SetAttributes(attribute.String("db.system.name", "postgresql"))
	return context.WithValue(ctx, stepKey{}, step)
}

func end(ctx context.Context, err error) {
	step, ok := ctx.Value(stepKey{}).(trace.Span)
	if !ok {
		return
	}
	if err != nil {
		telemetry.Fail(step)
		var pe *pgconn.PgError
		if errors.As(err, &pe) {
			step.SetAttributes(attribute.String("db.response.status_code", pe.Code))
		}
	}
	step.End()
}

// queryName is what a timeline calls a statement: the name it has in
// db/queries (sqlc leaves it in front of the text), or for one written in
// Go its first word. Never its text, which may have a value written into it.
func queryName(sql string) string {
	if rest, ok := strings.CutPrefix(sql, "-- name: "); ok {
		name, _, _ := strings.Cut(rest, " ")
		return name
	}
	sql = strings.TrimSpace(sql)
	end := strings.IndexFunc(sql, func(r rune) bool { return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') })
	if end < 0 {
		end = len(sql)
	}
	if end == 0 {
		return "statement"
	}
	return strings.ToUpper(sql[:end])
}
