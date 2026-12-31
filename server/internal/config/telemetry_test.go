package config

import (
	"strings"
	"testing"
)

func TestTelemetryIsOffUntilAReceiverIsNamed(t *testing.T) {
	const at = "http://collector:4318"
	all := Telemetry{Traces: true, Logs: true, Metrics: true}
	for name, c := range map[string]struct {
		env     map[string]string
		want    Telemetry
		problem string
	}{
		"nothing set":       {nil, Telemetry{}, ""},
		"empty in compose":  {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "", "OTEL_LOGS_EXPORTER": ""}, Telemetry{}, ""},
		"all":               {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": at}, all, ""},
		"two turned off":    {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": at, "OTEL_LOGS_EXPORTER": "none", "OTEL_METRICS_EXPORTER": "none"}, Telemetry{Traces: true}, ""},
		"one kind":          {map[string]string{"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": "http://loki:3100/otlp/v1/logs"}, Telemetry{Logs: true}, ""},
		"no scheme":         {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "collector:4318"}, Telemetry{}, "OTEL_EXPORTER_OTLP_ENDPOINT"},
		"unknown exporter":  {map[string]string{"OTEL_TRACES_EXPORTER": "zipkin"}, Telemetry{}, "OTEL_TRACES_EXPORTER"},
		"bad kind, all set": {map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": at, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "tempo"}, Telemetry{}, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"},
	} {
		env := base()
		media := map[string]string{"MEDIA_SECRET": "0123456789abcdef", "MEDIA_LIBRARIES": "/media"}
		for k, v := range c.env {
			env[k], media[k] = v, v
		}
		check := func(what string, got Telemetry, err error) {
			switch {
			case c.problem != "":
				if err == nil || !strings.Contains(err.Error(), c.problem) {
					t.Errorf("%s, %s: %v, want a problem with %s", name, what, err, c.problem)
				}
			case err != nil || got != c.want:
				t.Errorf("%s, %s: %+v %v, want %+v", name, what, got, err, c.want)
			}
		}
		var got Telemetry
		cfg, err := load(env)
		if err == nil {
			got = cfg.Telemetry
		}
		check("api and worker", got, err)
		got = Telemetry{}
		m, err := LoadMediaService(func(k string) (string, bool) { v, ok := media[k]; return v, ok })
		if err == nil {
			got = m.Telemetry
		}
		check("media", got, err)
	}
}
