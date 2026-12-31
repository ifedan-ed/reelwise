package telemetry

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// scope names this code as the source of its spans, records and numbers.
const scope = "reelwise"

// current is the process's tracer and requests its request numbers, each
// nil while its kind is off.
var (
	current  atomic.Pointer[sdktrace.TracerProvider]
	requests atomic.Pointer[metric.Float64Histogram]
)

// begin starts a timeline: a request or a job. A traceparent a visitor
// sends is never taken over, so nobody outside can add to a timeline or
// decide what is kept.
func begin(ctx context.Context, name string, kind trace.SpanKind) (context.Context, trace.Span) {
	p := current.Load()
	if p == nil {
		return ctx, noop.Span{}
	}
	return p.Tracer(scope).Start(ctx, name, trace.WithNewRoot(), trace.WithSpanKind(kind))
}

// Job starts the timeline of one run of a job, or does nothing while
// timelines are off. The caller ends the span, and marks it with Fail when
// the job failed.
func Job(ctx context.Context, name string) (context.Context, trace.Span) {
	return begin(ctx, "job "+name, trace.SpanKindInternal)
}

// On says whether ctx is inside a timeline that is still being drawn.
func On(ctx context.Context) bool {
	return current.Load() != nil && trace.SpanFromContext(ctx).IsRecording()
}

// Step starts one step (a query, a call) of ctx's timeline, or a span that
// does nothing outside one: work nobody's request or job asked for, such as
// a worker looking for work, draws nothing.
func Step(ctx context.Context, name string) (context.Context, trace.Span) {
	p := current.Load()
	if p == nil || !trace.SpanFromContext(ctx).IsRecording() {
		return ctx, noop.Span{}
	}
	return p.Tracer(scope).Start(ctx, name, trace.WithSpanKind(trace.SpanKindClient))
}

// Fail marks a span failed. The error's words stay out: they can name a
// file or a person.
func Fail(span trace.Span) { span.SetStatus(codes.Error, "") }

// traceID is the timeline's id for a log line, "" outside one or when it is
// not kept (sampling).
func traceID(ctx context.Context) string {
	if s := trace.SpanContextFromContext(ctx); s.IsSampled() {
		return s.TraceID().String()
	}
	return ""
}

// Client is c drawing each request as a step named after the service and
// the method, never the address. It shares c's connections. The service is
// sent no traceparent. No c (server.Spec calls nothing) stays none.
func Client(service string, c *http.Client) *http.Client {
	if c == nil {
		return nil
	}
	out := *c
	if out.Transport == nil {
		out.Transport = http.DefaultTransport
	}
	out.Transport = transport{service, out.Transport}
	return &out
}

type transport struct {
	service string
	next    http.RoundTripper
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !On(r.Context()) {
		return t.next.RoundTrip(r)
	}
	_, span := Step(r.Context(), t.service+" "+r.Method)
	span.SetAttributes(attribute.String("peer.service", t.service), attribute.String("http.request.method", r.Method))
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		Fail(span)
		span.End()
		return resp, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= 400 {
		Fail(span)
	}
	// The answer is read after this returns (a film, a model's words), and
	// that time is the step's too.
	resp.Body = &body{resp.Body, span}
	return resp, nil
}

// CloseIdleConnections lets http.Client's reach the real transport.
func (t transport) CloseIdleConnections() {
	if c, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// body ends its step when the answer has been read.
type body struct {
	io.ReadCloser
	span trace.Span
}

func (b *body) Close() error {
	b.span.End()
	return b.ReadCloser.Close()
}
