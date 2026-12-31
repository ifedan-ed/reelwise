package telemetry

import (
	"context"
	"log/slog"
	"runtime"
	"strconv"
	"strings"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"movienight/server/internal/logging"
)

// newLogHandler is next with the timeline's id (trace_id) in each line, and
// with logs on it also sends what may leave of it (clean.go) to the receiver.
func newLogHandler(next slog.Handler, logs *sdklog.LoggerProvider) slog.Handler {
	h := logHandler{next: next}
	if logs != nil {
		h.out = otelslog.NewHandler(scope, otelslog.WithLoggerProvider(logs))
	}
	return h
}

type logHandler struct{ next, out slog.Handler }

func (h logHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h logHandler) Handle(ctx context.Context, rec slog.Record) error {
	printed := rec
	if id := traceID(ctx); id != "" {
		printed = rec.Clone()
		printed.AddAttrs(slog.String("trace_id", id))
	}
	err := h.next.Handle(ctx, printed)
	if h.out != nil {
		_ = h.out.Handle(ctx, toSend(ctx, rec))
	}
	return err
}

func (h logHandler) WithAttrs(a []slog.Attr) slog.Handler {
	h.next = h.next.WithAttrs(a)
	if h.out != nil {
		var kept []slog.Attr
		for _, x := range a {
			if x, ok := cleanAttr(context.Background(), x); ok {
				kept = append(kept, x)
			}
		}
		h.out = h.out.WithAttrs(kept)
	}
	return h
}

func (h logHandler) WithGroup(name string) slog.Handler {
	h.next = h.next.WithGroup(name)
	if h.out != nil {
		h.out = h.out.WithGroup(name)
	}
	return h
}

// servingPanic starts net/http's own line about a handler that panicked,
// which goes on with the caller's address, what it panicked with and the
// stack. (The API catches its panics itself; the media service does not.)
const servingPanic = "http: panic serving "

// toSend is the record the receiver gets for a line. An ERROR also carries
// what went wrong and where, under the names OpenTelemetry gives an
// exception: that is an error report to whatever reads it. A line another
// package printed (net/http's, with a caller's address) goes without words.
func toSend(ctx context.Context, rec slog.Record) slog.Record {
	level, said, stack := rec.Level, "", ""
	msg := rec.Message
	if from, _ := runtime.CallersFrames([]uintptr{rec.PC}).Next(); !strings.HasPrefix(from.Function, "movienight/") && !strings.HasPrefix(from.Function, "main.") {
		msg = "a library's line"
		if rest, ok := strings.CutPrefix(rec.Message, servingPanic); ok {
			level, msg = slog.LevelError, "panic while serving a request"
			if at := strings.LastIndex(rest, "\ngoroutine "); at >= 0 {
				_, said, _ = strings.Cut(rest[:at], ": ")
				said, stack = panicText(said), frames(rest[at+1:])
			}
		}
	}
	out := slog.NewRecord(rec.Time, level, msg, 0)
	if info := logging.FromContext(ctx); info != nil {
		out.AddAttrs(slog.String("rid", info.RID))
	}
	rec.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "err":
			// Only an error itself: a text under this name can be another
			// program's words (ffmpeg's name the file).
			if err, ok := a.Value.Any().(error); ok && err != nil {
				said, stack = describe(err)
				if level < slog.LevelError {
					out.AddAttrs(slog.String("err", said))
				}
			}
		case "panic":
			said = panicText(a.Value.String())
		default:
			if a, ok := cleanAttr(ctx, a); ok {
				out.AddAttrs(a)
			}
		}
		return true
	})
	if level >= slog.LevelError {
		kind, message := "error", msg
		if said != "" {
			kind, message = said, msg+": "+said
		}
		if stack == "" {
			stack = here()
		}
		out.AddAttrs(slog.String("exception.type", kind), slog.String("exception.message", message),
			slog.String("exception.stacktrace", stack))
	}
	return out
}

// here is where this goroutine is: functions, files and lines. (What
// debug.Stack prints also has the calls' arguments, a person's id too.)
func here() string {
	pc := make([]uintptr, 64)
	at := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	var b strings.Builder
	for {
		f, more := at.Next()
		b.WriteString(f.Function + "\n\t" + f.File + ":" + strconv.Itoa(f.Line) + "\n")
		if !more {
			return b.String()
		}
	}
}

// frames is a printed stack in the form of here: without the goroutine's
// line, the arguments and the offsets.
func frames(printed string) string {
	var b strings.Builder
	for line := range strings.Lines(printed) {
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "" || strings.HasPrefix(line, "goroutine "):
			continue
		case strings.HasPrefix(line, "\t"):
			line, _, _ = strings.Cut(line, " +0x")
		case strings.HasPrefix(line, "created by "):
			line, _, _ = strings.Cut(line, " in goroutine ")
		default:
			line = line[:max(strings.LastIndex(line, "("), 0)]
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}
