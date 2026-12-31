// Package telemetry sends what Reelwise has to say about itself to any
// OpenTelemetry receiver over OTLP/HTTP, set up with OpenTelemetry's own
// variables (docs/configuration.md, "OpenTelemetry"): timelines of requests
// and jobs (spans.go, http.go), the log and its errors (logs.go), and how
// many requests each route had and how long they took (http.go). Another
// monitoring tool is another address, never a change here.
//
// Off (no address set) nothing is started and no request is wrapped. On,
// each kind goes into a bounded queue that a goroutine of its own sends in
// batches; when the receiver is slow or gone, what does not fit is dropped
// and nobody waits.
//
// Nothing about a person or a film is in any of it. Spans and numbers carry
// only what the code itself names (a route pattern, a query's name, a job's
// name, a service, a status); what a log record may carry is in clean.go.
package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"movienight/server/internal/config"
)

// The services' names, one per process.
const (
	API    = "reelwise-api"
	Worker = "reelwise-worker"
	Media  = "reelwise-media"
)

// flushTime bounds the last send when the process stops.
const flushTime = 2 * time.Second

// warnEvery is how often a receiver that takes nothing is a line in the log.
const warnEvery = 5 * time.Minute

// Start sends the kinds that are on from this process, which appears as
// service unless OTEL_SERVICE_NAME says otherwise. Addresses, headers,
// sampling and batch sizes are read from OpenTelemetry's variables by its
// own packages. It returns the log to use from here on (log itself when
// everything is off) and a function that sends what is left and stops.
func Start(ctx context.Context, on config.Telemetry, service, release string, log *slog.Logger) (*slog.Logger, func(), error) {
	if !on.Any() {
		return log, func() {}, nil
	}
	client := &http.Client{Timeout: 10 * time.Second}
	var warned atomic.Int64
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		last, now := warned.Load(), time.Now().UnixNano()
		if (last == 0 || now-last > int64(warnEvery)) && warned.CompareAndSwap(last, now) {
			log.Warn("telemetry not sent", "err", err) // the log on stdout only
		}
	}))
	var to Sinks
	if on.Traces {
		x, err := otlptracehttp.New(ctx, otlptracehttp.WithHTTPClient(client))
		if err != nil {
			return nil, nil, err
		}
		to.Spans = sdktrace.NewBatchSpanProcessor(x)
	}
	if on.Logs {
		x, err := otlploghttp.New(ctx, otlploghttp.WithHTTPClient(client))
		if err != nil {
			return nil, nil, err
		}
		to.Logs = sdklog.NewBatchProcessor(x)
	}
	if on.Metrics {
		x, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithHTTPClient(client))
		if err != nil {
			return nil, nil, err
		}
		to.Metrics = sdkmetric.NewPeriodicReader(x)
	}
	return StartWith(ctx, service, release, to, log)
}

// Sinks are where each kind goes; nil leaves a kind off.
type Sinks struct {
	Spans   sdktrace.SpanProcessor
	Logs    sdklog.Processor
	Metrics sdkmetric.Reader
}

// StartWith is Start with the places things go to: tests keep them.
func StartWith(ctx context.Context, service, release string, to Sinks, log *slog.Logger) (*slog.Logger, func(), error) {
	// Only these name the process: no host name, command line or user.
	names := []attribute.KeyValue{attribute.String("service.name", service)}
	if release != "" {
		names = append(names, attribute.String("service.version", release))
	}
	res, err := resource.New(ctx, resource.WithAttributes(names...), resource.WithFromEnv())
	if err != nil {
		return nil, nil, err
	}
	var ends []func(context.Context) error
	if to.Spans != nil {
		p := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(to.Spans), sdktrace.WithResource(res))
		current.Store(p)
		ends = append(ends, func(ctx context.Context) error {
			current.CompareAndSwap(p, nil)
			return p.Shutdown(ctx)
		})
	}
	var logs *sdklog.LoggerProvider
	if to.Logs != nil {
		logs = sdklog.NewLoggerProvider(sdklog.WithProcessor(to.Logs), sdklog.WithResource(res))
		ends = append(ends, logs.Shutdown)
	}
	if to.Metrics != nil {
		p := sdkmetric.NewMeterProvider(sdkmetric.WithReader(to.Metrics), sdkmetric.WithResource(res))
		h, err := p.Meter(scope).Float64Histogram("http.server.request.duration", metric.WithUnit("s"),
			metric.WithDescription("Requests by route, and how long each took to be answered in full."),
			metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60))
		if err != nil {
			return nil, nil, err
		}
		requests.Store(&h)
		ends = append(ends, func(ctx context.Context) error {
			requests.CompareAndSwap(&h, nil)
			return p.Shutdown(ctx)
		})
	}
	return slog.New(newLogHandler(log.Handler(), logs)), func() {
		ctx, cancel := context.WithTimeout(context.Background(), flushTime)
		defer cancel()
		var all sync.WaitGroup
		for _, end := range ends {
			all.Go(func() { _ = end(ctx) })
		}
		all.Wait()
	}, nil
}
