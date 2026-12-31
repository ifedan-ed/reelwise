package telemetry

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// healthPath is the containers' health check, on the API and the media
// service alike: asked every few seconds, it is not drawn or counted.
const healthPath = "/healthz"

// Request starts the timeline of one request, with ctx as its context. The
// caller calls done when the request has been answered, with the pattern
// the ServeMux matched ("" for none) and the status. With timelines and
// numbers off it returns ctx and a done that does nothing.
func Request(ctx context.Context, r *http.Request) (_ context.Context, done func(pattern string, status int)) {
	count := requests.Load()
	if (current.Load() == nil && count == nil) || r.URL.Path == healthPath {
		return ctx, func(string, int) {}
	}
	start, method := time.Now(), methodOf(r.Method)
	ctx, span := begin(ctx, method, trace.SpanKindServer)
	return ctx, func(pattern string, status int) {
		attrs := []attribute.KeyValue{attribute.String("http.request.method", method), attribute.Int("http.response.status_code", status)}
		if route := routeOf(pattern); route != "" {
			span.SetName(method + " " + route)
			attrs = append(attrs, attribute.String("http.route", route))
		}
		span.SetAttributes(attrs...)
		if status >= 500 {
			Fail(span)
		}
		span.End()
		if count != nil {
			(*count).Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attrs...))
		}
	}
}

// routeOf is the path of a ServeMux pattern: "GET /x/{id}" is "/x/{id}".
// Never a request's own path, which can hold a ticket or a visitor's words.
func routeOf(pattern string) string {
	if _, path, ok := strings.Cut(pattern, " "); ok {
		return path
	}
	return pattern
}

// methodOf is the request's method, or "_OTHER" for one a visitor made up.
func methodOf(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}
	return "_OTHER"
}

// Handler draws and counts the requests of mux, for a service without an
// access log of its own (the media service). With timelines and numbers off
// it is mux itself.
func Handler(mux http.Handler) http.Handler {
	if current.Load() == nil && requests.Load() == nil {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, done := Request(r.Context(), r)
		r = r.WithContext(ctx)
		sent := &writer{ResponseWriter: w}
		finished := false
		defer func() {
			status := sent.status
			if status == 0 {
				status = http.StatusOK
				if !finished { // a panic before any answer
					status = http.StatusInternalServerError
				}
			}
			done(r.Pattern, status) // the mux wrote the pattern into r
		}()
		mux.ServeHTTP(sent, r)
		finished = true
	})
}

// writer notes the status of an answer. The bytes pass through untouched:
// ReadFrom keeps a file's sendfile, Flush an answer sent as it is made, and
// Unwrap the deadlines (http.ResponseController).
type writer struct {
	http.ResponseWriter
	status int
}

func (w *writer) sent(code int) {
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
}

func (w *writer) WriteHeader(code int) {
	w.sent(code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *writer) Write(b []byte) (int, error) {
	w.sent(http.StatusOK)
	return w.ResponseWriter.Write(b)
}

func (w *writer) ReadFrom(src io.Reader) (int64, error) {
	w.sent(http.StatusOK)
	// io.Copy uses the connection's own ReadFrom when it has one.
	return io.Copy(w.ResponseWriter, src)
}

func (w *writer) Flush() { _ = w.FlushError() }

// FlushError is what http.ResponseController calls.
func (w *writer) FlushError() error {
	w.sent(http.StatusOK)
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }
