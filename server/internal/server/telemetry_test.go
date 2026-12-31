package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"movienight/server/internal/httpx"
	"movienight/server/internal/jobs"
	"movienight/server/internal/telemetry"
	"movienight/server/internal/testenv"
)

// records keeps the log records a test sent, as text.
type records struct {
	mu  sync.Mutex
	all []string
}

func (r *records) OnEmit(_ context.Context, rec *sdklog.Record) error {
	text := rec.Severity().String() + " " + rec.Body().String()
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		text += " " + string(kv.Key) + "=" + kv.Value.String()
		return true
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = append(r.all, text)
	return nil
}
func (*records) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }
func (*records) Shutdown(context.Context) error                         { return nil }
func (*records) ForceFlush(context.Context) error                       { return nil }

// Requests, films and jobs of a whole Reelwise with its media service are
// drawn, logged and counted, and nothing of who asked, what they searched
// for, which film it was or where it lies is in any of it, also when a
// request, a conversion and a job fail.
func TestTelemetryNamesNobodyAndNoFilm(t *testing.T) {
	spans, said, numbers := tracetest.NewSpanRecorder(), &records{}, sdkmetric.NewManualReader()
	var stop func()
	testenv.WrapLog = func(log *slog.Logger) *slog.Logger {
		out, end, err := telemetry.StartWith(context.Background(), telemetry.API, "test",
			telemetry.Sinks{Spans: spans, Logs: said, Metrics: numbers}, log)
		if err != nil {
			t.Fatal(err)
		}
		stop = end
		// The media service is built first; both use the one log.
		testenv.WrapLog = func(log *slog.Logger) *slog.Logger { return slog.New(out.Handler()) }
		return out
	}
	t.Cleanup(func() {
		testenv.WrapLog = func(log *slog.Logger) *slog.Logger { return log }
		if stop != nil {
			stop()
		}
	})
	f := startLibraries(t)
	who := f.s.Client("quillfeather", true)
	who.Headers.Set("User-Agent", "Zanzibar-agent")

	// A search, a film played as it is with a range, one converted.
	want(t, who.Do(t, "GET", "/api/v1/search?q=zanzibar", nil), 200)
	w := watchLib(t, who, "/api/v1/title/movie/603/watch", "")
	if _, body := get(t, who, w.URL); len(body) < 1000 {
		t.Fatalf("the film is %d bytes", len(body))
	}
	remux := watchLib(t, who, "/api/v1/title/movie/604/watch", "")
	base := strings.TrimSuffix(remux.URL, "main.m3u8")
	get(t, who, base+"hls/init.mp4")

	// Failures: a film that is no longer a film, a broken table, a page
	// that is not there asked with a made-up traceparent.
	wide := filepath.Join(f.films, "Wide Film (2003) [tmdbid-605]", "Wide Film (2003).mkv")
	bad := watchLib(t, who, "/api/v1/title/movie/605/watch", "")
	if err := os.WriteFile(wide, []byte("not a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"hls/init.mp4", "subtitles/2.vtt", "attachments/4"} {
		who.Do(t, "GET", strings.TrimSuffix(bad.URL, "main.m3u8")+part, nil)
	}
	exec(t, f.s, "ALTER TABLE lists RENAME TO lists_gone")
	broken := who.Do(t, "GET", "/api/v1/lists", nil)
	exec(t, f.s, "ALTER TABLE lists_gone RENAME TO lists")
	if broken.StatusCode != http.StatusInternalServerError {
		t.Fatalf("a broken table answers %d", broken.StatusCode)
	}
	who.Do(t, "GET", "/Zanzibar/quillfeather", nil, "Traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")

	// A request whose error names a title and a person, with no quotes.
	fails := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = f.s.App.RW.Fail(r.Context(), errors.New("no match for Zanzibar Film (2019) of quillfeather"))
		w.WriteHeader(http.StatusInternalServerError)
	})
	httpx.Handler(fails, "", f.s.App.RW.Log).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/fails", nil))

	// A job that fails with everything in its error.
	runner := jobs.NewRunner(f.s.Pool, f.s.App.RW.Log)
	for name, run := range map[string]func(context.Context) error{
		"test-fails": func(ctx context.Context) error {
			_, err := f.s.Pool.Exec(ctx, "SELECT 'zanzibar'::int FROM users WHERE username = $1", "quillfeather")
			_, open := os.Open(filepath.Join(f.films, "Zanzibar Film: Two.mkv"))
			return errors.Join(errors.New("no match for Zanzibar Film (2019) of quillfeather"), err, open)
		},
		"test-panics": func(context.Context) error { panic("Zanzibar Film") },
	} {
		if !runner.RunOnce(context.Background(), jobs.Job{Name: name, Run: run}, time.Now()) {
			t.Fatalf("%s did not run", name)
		}
	}
	f.s.App.RW.Settle()

	drawn := tracetest.SpanStubsFromReadOnlySpans(spans.Ended())
	names, steps := map[string]string{}, map[string]int{}
	var all []string
	for _, s := range drawn {
		if !s.Parent.IsValid() {
			names[s.Name] = s.SpanContext.TraceID().String()
		} else {
			steps[s.SpanContext.TraceID().String()+" "+s.Name]++
			steps[s.SpanContext.TraceID().String()]++
		}
		if s.SpanContext.TraceID().String() == "0af7651916cd43dd8448eb211c80319c" {
			t.Error("a visitor's traceparent was taken over")
		}
		if s.Name == "job test-fails" && s.Status.Code.String() != "Error" {
			t.Errorf("the failed job's status: %v", s.Status)
		}
		b, _ := json.Marshal(s)
		all = append(all, string(b))
	}
	for _, name := range []string{"GET /api/v1/search", "GET /api/v1/stream/{ticket}/{path...}", "GET /v1/file", "GET /api/v1/lists",
		"job test-fails", "job test-panics"} {
		if names[name] == "" {
			t.Errorf("%s was not drawn; drawn: %v", name, names)
		}
	}
	for _, name := range []string{"GET /api/v1/search", "job test-fails"} {
		if steps[names[name]] == 0 {
			t.Errorf("%s has no steps in it", name)
		}
	}
	if steps[names["GET /api/v1/stream/{ticket}/{path...}"]+" media GET"] == 0 {
		t.Error("the stream has no call to the media service in it")
	}

	said.mu.Lock()
	defer said.mu.Unlock()
	lines := strings.Join(said.all, "\n")
	for _, one := range []string{"route=/api/v1/search", "media: request failed", "err=ffprobe failed", "Postgres error 42P01",
		"exception.type=error ", "exception.message=request failed: error ", "job=test-fails", "Postgres error 22P02", "*fs.PathError: no such file or directory", "job=test-panics"} {
		if !strings.Contains(lines, one) {
			t.Errorf("no record has %q", one)
		}
	}
	// A person's number leaves in no form: OTLP packs numbers, so the names
	// of the attributes are looked at, not the digits.
	for _, one := range said.all {
		for _, key := range []string{"user", "uid", "digest", "play", "profile", "account", "device", "tmdb_id", "file", "id"} {
			if strings.Contains(one, " "+key+"=") {
				t.Errorf("%s was sent: %s", key, one)
			}
		}
		if strings.Contains(one, "0x") {
			t.Errorf("a stack has its arguments: %s", one)
		}
	}
	var counted metricdata.ResourceMetrics
	if err := numbers.Collect(context.Background(), &counted); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(counted)
	if !strings.Contains(string(b), "/api/v1/stream/{ticket}/{path...}") {
		t.Errorf("the stream was not counted: %s", b)
	}
	all = append(all, string(b))
	all = append(all, said.all...)
	secrets := []string{"quillfeather", "zanzibar", "example.com", "127.0.0.1", "plain film", "box film", "wide film", "tmdbid", "some show",
		strings.ToLower(f.folder), strings.ToLower(w.Ticket), strings.ToLower(remux.Ticket), strings.ToLower(w.PlayID), testenv.MediaSecret}
	for _, one := range all {
		for _, secret := range secrets {
			if secret == "" {
				t.Fatal("an empty secret")
			}
			if strings.Contains(strings.ToLower(one), secret) {
				t.Errorf("%q was sent: %s", secret, one)
			}
		}
	}
}
