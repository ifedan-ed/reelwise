package config

import (
	"fmt"
	"net/url"
)

// Telemetry is what goes to an OpenTelemetry receiver (internal/telemetry):
// a kind is on when an address is set for it. The addresses themselves,
// headers and the rest are read from OpenTelemetry's own variables by its
// packages; here it is only decided whether to start them.
type Telemetry struct{ Traces, Logs, Metrics bool }

// Any reports whether anything is sent.
func (t Telemetry) Any() bool { return t.Traces || t.Logs || t.Metrics }

func (r *reader) telemetry() Telemetry {
	all := r.receiver("OTEL_EXPORTER_OTLP_ENDPOINT")
	kind := func(exporter, endpoint string) bool {
		own := r.receiver(endpoint)
		switch v := r.optional(exporter); v {
		case "", "otlp":
			return own || all
		case "none":
		default:
			r.fail(fmt.Sprintf("%s must be otlp or none, not %q", exporter, v))
		}
		return false
	}
	return Telemetry{
		Traces:  kind("OTEL_TRACES_EXPORTER", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"),
		Logs:    kind("OTEL_LOGS_EXPORTER", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"),
		Metrics: kind("OTEL_METRICS_EXPORTER", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"),
	}
}

// receiver is whether name holds a receiver's address. OpenTelemetry's
// packages would only warn of a bad one and send to localhost instead. The
// value is not repeated: it can have a key in it.
func (r *reader) receiver(name string) bool {
	v := r.optional(name)
	if v == "" {
		return false
	}
	if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		r.fail(name + " must be an http(s) address, such as http://collector:4318")
	}
	return true
}
