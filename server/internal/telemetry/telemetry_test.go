package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"movienight/server/internal/config"
	"movienight/server/internal/logging"
)

var discard = slog.New(slog.DiscardHandler)

// keep turns timelines on for the test and hands back what they drew.
func keep(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	_, stop, err := StartWith(context.Background(), API, "test", Sinks{Spans: rec}, discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return rec
}

// receiver starts all kinds, sent to url as a server with the setting does.
func receiver(t *testing.T, url string, log *slog.Logger) (*slog.Logger, func()) {
	t.Helper()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", url)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "x-key=k")
	log, stop, err := Start(context.Background(), config.Telemetry{Traces: true, Logs: true, Metrics: true}, API, "test", log)
	if err != nil {
		t.Fatal(err)
	}
	return log, stop
}

// Off: the same log, the same handler, no goroutine, nothing drawn.
func TestOffStartsNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	log, stop, err := Start(context.Background(), config.Telemetry{}, API, "test", discard)
	if err != nil || log != discard {
		t.Fatalf("%v, another log: %t", err, log != discard)
	}
	defer stop()
	mux := http.NewServeMux()
	if h, ok := Handler(mux).(*http.ServeMux); !ok || h != mux {
		t.Error("the handler is wrapped")
	}
	ctx := context.Background()
	got, done := Request(ctx, httptest.NewRequest("GET", "/x", nil))
	done("GET /x", 200)
	job, span := Job(ctx, "x")
	step, one := Step(ctx, "x")
	if got != ctx || job != ctx || step != ctx || span.IsRecording() || one.IsRecording() || On(ctx) {
		t.Error("something is drawn")
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("%d goroutines, %d before", after, before)
	}
}

// All kinds arrive at their standard addresses with the receiver's key
// before the stop returns: a timeline, a log line that names it, an error
// with its place, and the request's number under its route.
func TestAllKindsArrive(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.URL.Path] += r.Header.Get("X-Key") + " " + string(b)
		mu.Unlock()
	}))
	defer srv.Close()
	var printed bytes.Buffer
	log, stop := receiver(t, srv.URL, logging.New(&printed, slog.LevelInfo))
	ctx, done := Request(context.Background(), httptest.NewRequest("GET", "/api/v1/title/movie/603", nil))
	log.ErrorContext(ctx, "request failed", "err", fmt.Errorf("no match for Nosferatu: %w", syscall.ENOSPC))
	log.DebugContext(ctx, "too fine")
	done("GET /api/v1/title/{media}/{id}", 500)
	_, health := Request(context.Background(), httptest.NewRequest("GET", healthPath, nil))
	health("GET "+healthPath, 200)
	stop()
	mu.Lock()
	defer mu.Unlock()
	id := traceID(ctx)
	if !strings.Contains(printed.String(), `"trace_id":"`+id+`"`) || strings.Contains(printed.String(), "exception") {
		t.Errorf("the printed line: %s", printed.String())
	}
	raw := make([]byte, 16)
	_, _ = fmt.Sscanf(id, "%x", &raw)
	for path, wants := range map[string][]string{
		"/v1/traces":  {"k ", API, "GET /api/v1/title/{media}/{id}", string(raw)},
		"/v1/logs":    {"k ", API, "request failed", "exception.message", syscall.ENOSPC.Error(), "exception.stacktrace", "telemetry_test.go", string(raw)},
		"/v1/metrics": {"k ", API, "http.server.request.duration", "/api/v1/title/{media}/{id}"},
	} {
		for _, want := range wants {
			if !strings.Contains(got[path], want) {
				t.Errorf("%s has no %q (%d bytes)", path, want, len(got[path]))
			}
		}
		for _, no := range []string{"/movie/603", healthPath, "too fine", "Nosferatu"} {
			if strings.Contains(got[path], no) {
				t.Errorf("%s has %q", path, no)
			}
		}
	}
}

// A receiver that never answers, answers errors, or is not there holds up
// neither the requests (far more than the queue takes) nor the stop.
func TestReceiverNeverHoldsUp(t *testing.T) {
	hang := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hang }))
	defer slow.Close()
	defer close(hang)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer broken.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	for name, url := range map[string]string{"slow": slow.URL, "broken": broken.URL, "gone": gone.URL} {
		t.Run(name, func(t *testing.T) {
			log, stop := receiver(t, url, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			mux := http.NewServeMux()
			mux.HandleFunc("GET /x", func(w http.ResponseWriter, r *http.Request) { log.InfoContext(r.Context(), "request") })
			h, r := Handler(mux), httptest.NewRequest("GET", "/x", nil)
			start := time.Now()
			for range 6_000 {
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("6,000 requests took %v", took)
			}
			start = time.Now()
			stop()
			if took := time.Since(start); took > flushTime+time.Second {
				t.Errorf("the stop took %v", took)
			}
		})
	}
}

// A call is a step of its request with the service's name and the status,
// until its answer is read; the address, the headers and the bodies are
// not in it, and the service is told nothing.
func TestCallSaysNothingOfItsAddress(t *testing.T) {
	var sent http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Clone()
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "nosferatu answer")
	}))
	defer srv.Close()
	rec := keep(t)
	ctx, span := Job(context.Background(), "plays")
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/nosferatu?api_key=nosferatu", strings.NewReader("nosferatu"))
	req.Header.Set("Authorization", "Bearer nosferatu")
	res, err := Client("jellyfin", srv.Client()).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(rec.Ended()); n != 0 {
		t.Fatalf("%d steps ended before the answer was read", n)
	}
	_ = res.Body.Close()
	span.End()
	got := tracetest.SpanStubsFromReadOnlySpans(rec.Ended())
	if len(got) != 2 || got[0].Name != "jellyfin POST" || got[1].Name != "job plays" ||
		got[0].Parent.SpanID() != got[1].SpanContext.SpanID() || got[0].Status.Code.String() != "Error" {
		t.Fatalf("spans: %+v", got)
	}
	all, _ := json.Marshal(got)
	for _, secret := range []string{"nosferatu", "127.0.0.1", "Bearer"} {
		if strings.Contains(string(all), secret) {
			t.Errorf("%q is in a span: %s", secret, all)
		}
	}
	if sent.Get("Traceparent") != "" {
		t.Error("a traceparent was sent")
	}
}

// conn is a connection's writer that notes what reached its ReadFrom.
type conn struct {
	*httptest.ResponseRecorder
	from []io.Reader
}

func (c *conn) ReadFrom(r io.Reader) (int64, error) {
	c.from = append(c.from, r)
	return io.Copy(c.ResponseRecorder, r)
}

// A film's bytes go through the middleware as they did without it: a file
// reaches the connection's own ReadFrom unread (sendfile), a range is a
// range, and what is flushed is at the reader before the handler ends.
func TestStreamsPassThrough(t *testing.T) {
	rec := keep(t)
	film := filepath.Join(t.TempDir(), "Nosferatu (1922).mp4")
	if err := os.WriteFile(film, bytes.Repeat([]byte("0123456789"), 300_000), 0o600); err != nil {
		t.Fatal(err)
	}
	goOn := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stream/{ticket}/{path...}", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, film) })
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "first")
		w.(http.Flusher).Flush()
		<-goOn
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Errorf("the write deadline: %v", err)
		}
		_, _ = io.WriteString(w, "second")
	})
	h := Handler(mux)

	r := httptest.NewRequest("GET", "/stream/secret-ticket/stream.mp4", nil)
	r.Header.Set("Range", "bytes=1000005-1000014")
	c := &conn{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(c, r)
	if c.Code != http.StatusPartialContent || c.Body.String() != "5678901234" || c.Header().Get("Content-Range") != "bytes 1000005-1000014/3000000" {
		t.Errorf("range: %d %q %v", c.Code, c.Body.String(), c.Header())
	}
	if len(c.from) != 1 {
		t.Fatalf("ReadFrom was called %d times", len(c.from))
	}
	if lr, ok := c.from[0].(*io.LimitedReader); !ok {
		t.Errorf("ReadFrom got a %T: no sendfile", c.from[0])
	} else if _, ok := lr.R.(*os.File); !ok {
		t.Errorf("ReadFrom got a %T: no sendfile", lr.R)
	}

	srv := httptest.NewServer(h)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	first := make([]byte, 5)
	if _, err := io.ReadFull(res.Body, first); err != nil || string(first) != "first" {
		t.Fatalf("before the handler ended: %q %v", first, err)
	}
	close(goOn)
	if rest, _ := io.ReadAll(res.Body); string(rest) != "second" {
		t.Errorf("the rest: %q", rest)
	}

	got := tracetest.SpanStubsFromReadOnlySpans(rec.Ended())
	if len(got) == 0 || got[0].Name != "GET /stream/{ticket}/{path...}" {
		t.Fatalf("spans: %+v", got)
	}
	if all, _ := json.Marshal(got); strings.Contains(string(all), "secret-ticket") || !strings.Contains(string(all), "206") {
		t.Errorf("span: %s", all)
	}
}

// A handler that panics is drawn as failed and panics on; a visitor's own
// method and traceparent are not taken over.
func TestPanicsAndStrangers(t *testing.T) {
	rec := keep(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/boom", func(http.ResponseWriter, *http.Request) { panic("Nosferatu") })
	h := Handler(mux)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/boom", nil))
	}()
	r := httptest.NewRequest("NOSFERATU", "/Nosferatu", nil)
	r.Header.Set("Traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	h.ServeHTTP(httptest.NewRecorder(), r)
	got := tracetest.SpanStubsFromReadOnlySpans(rec.Ended())
	if len(got) != 2 || got[0].Name != "GET /boom" || got[0].Status.Code.String() != "Error" || got[1].Name != "_OTHER" {
		t.Fatalf("spans: %+v", got)
	}
	if all, _ := json.Marshal(got); strings.Contains(strings.ToLower(string(all)), "nosferatu") || strings.Contains(string(all), "0af7651916cd43dd") {
		t.Errorf("spans: %s", all)
	}
}

type outsider struct{ said string }

func (o outsider) Error() string { return "Radarr: " + o.said }
func (o outsider) Brief() string { return "Radarr: HTTP 400" }

// Of an error its types and fixed words are sent, never its text.
func TestDescribe(t *testing.T) {
	_, open := os.Open("/media/Films/Nosferatu (1922).mkv")
	_, number := strconv.Atoi("Nosferatu")
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("no match for Nosferatu (1922)"), "error"},
		{fmt.Errorf("reading Nosferatu: %w", open), "*fs.PathError: no such file or directory"},
		{fmt.Errorf("adding: %w", outsider{"Nosferatu has already been added"}), "Radarr: HTTP 400"},
		{errors.Join(outsider{"Nosferatu"}, number, errors.New("Nosferatu")), "Radarr: HTTP 400: *strconv.NumError"},
		{&url.Error{Op: "Get", URL: "https://api.example/?query=nosferatu", Err: context.DeadlineExceeded}, "*url.Error: context deadline exceeded"},
		{&pgconn.PgError{Code: "23505", Message: "duplicate key nosferatu", ConstraintName: "users_username_key"}, "Postgres error 23505 (users_username_key)"},
		{fmt.Errorf("Nosferatu: %w", pgx.ErrNoRows), "no rows in result set"},
		{&textproto.Error{Code: 550, Msg: "nosferatu@example.org unknown"}, "the mail server answered 550"},
	} {
		if got, _ := describe(c.err); got != c.want {
			t.Errorf("%v\n  is described as %q\n  want            %q", c.err, got, c.want)
		}
	}
	said, stack := describe(&Panic{Said: "Nosferatu\ngoroutine 7", Stack: "goroutine 7 [running]:\n" +
		"main.(*T).f(0x5ec7e7, {0xc000, 0x2})\n\t/src/main.go:1 +0x1b\ncreated by main.g in goroutine 1\n\t/src/main.go:9 +0x2c\n"})
	if said != "panic" || stack != "main.(*T).f\n\t/src/main.go:1\ncreated by main.g\n\t/src/main.go:9\n" {
		t.Errorf("a job's panic: %q %q", said, stack)
	}
	if said, _ := describe(&Panic{Said: "runtime error: index out of range [3] with length 2"}); said != "runtime error: index out of range [3] with length 2" {
		t.Errorf("Go's own panic: %q", said)
	}
}

// withPerson is a call whose argument is a person's number: a printed stack
// has it as 0x5ec7e7.
//
//go:noinline
func withPerson(id int64, do func()) int64 {
	do()
	return id + 1
}

const person = 0x5ec7e7

// A stack is sent as places, without the arguments of the calls: of an
// error where it is logged and of a panic in a job.
func TestStacksHaveNoArguments(t *testing.T) {
	var printed string
	logged := toStack(func(log *slog.Logger) {
		withPerson(person, func() { log.Error("x", "err", errors.New("y")) })
	})
	inJob := toStack(func(log *slog.Logger) {
		defer func() {
			p := &Panic{Said: fmt.Sprint(recover()), Stack: string(debug.Stack())}
			printed = p.Stack
			log.Error("x", "err", p)
		}()
		withPerson(person, func() { panic("Nosferatu") })
	})
	if !strings.Contains(printed, "0x5ec7e7") {
		t.Fatalf("the test's number is not in the printed stack: %s", printed)
	}
	for name, stack := range map[string]string{"logged": logged, "in a job": inJob} {
		if strings.Contains(stack, "0x") || strings.Contains(stack, "goroutine") || !strings.Contains(stack, "telemetry.withPerson\n") || !strings.Contains(stack, "telemetry_test.go:") {
			t.Errorf("%s: %s", name, stack)
		}
	}
}

// stackOf is a handler that keeps the stack toSend gives a line.
type stackOf struct {
	slog.Handler
	to *string
}

func (s stackOf) Enabled(context.Context, slog.Level) bool { return true }
func (s stackOf) Handle(ctx context.Context, rec slog.Record) error {
	toSend(ctx, rec).Attrs(func(a slog.Attr) bool {
		if a.Key == "exception.stacktrace" {
			*s.to = a.Value.String()
		}
		return true
	})
	return nil
}

func toStack(do func(*slog.Logger)) (stack string) {
	do(slog.New(stackOf{slog.DiscardHandler, &stack}))
	return stack
}

// What net/http prints itself (a caller's address, what a handler panicked
// with) goes without its words; a panic is still an error with its place.
func TestLinesOfTheWebServer(t *testing.T) {
	var mu sync.Mutex
	var got string
	to := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/v1/logs" {
			got += string(b)
		}
	}))
	defer to.Close()
	var printed bytes.Buffer
	log, stop := receiver(t, to.URL, logging.New(&printed, slog.LevelInfo))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.WriteHeader(200)
		withPerson(person, func() { panic("Nosferatu\ngoroutine of Nosferatu") })
	}))
	srv.Config.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelWarn)
	srv.Start()
	if res, err := http.Get(srv.URL); err == nil {
		_ = res.Body.Close()
	}
	srv.Close()
	stop()
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(printed.String(), "Nosferatu") {
		t.Errorf("the printed line lost its words: %s", printed.String())
	}
	for _, want := range []string{"a library's line", "panic while serving a request", "exception.stacktrace", "telemetry_test.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("no record has %q", want)
		}
	}
	for _, no := range []string{"Nosferatu", "127.0.0.1", "superfluous", "0x"} {
		if strings.Contains(got, no) {
			t.Errorf("%q was sent", no)
		}
	}
}
