package telemetry

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"movienight/server/internal/logging"
)

// What a log record sent to the receiver may carry. The log on stdout stays
// as it is, on the install's own disk; what leaves for another program is
// less: no person (not even the numeric id), no title, no file or folder,
// no search, no ticket or token, no address.
//
//   - An attribute goes only when its key is in kept: a new one stays out
//     until somebody has thought about it.
//   - A message goes when it is this server's own, and those are fixed
//     texts: TestMessagesAreFixed reads every log call.
//   - A stack goes as functions, files and lines, never the arguments.
//   - An error goes as its types and fixed words, never its text (describe).
//   - A route is the pattern the mux matched, never the path asked for.

// kept are the attributes sent as they are: counts, times and the code's
// own words for its jobs, kinds and services. (Not "source", a player's
// name for itself in a scrobble, nor "finish", the model's word.)
var kept = map[string]bool{
	"status": true, "ms": true, "seconds": true, "took": true, "attempt": true, "attempts": true, "ok": true,
	"job": true, "kind": true, "schedule": true, "due": true, "next": true, "next_try": true, "retry": true, "result": true,
	"service": true, "component": true, "for_s": true, "minutes": true, "peak_rss_mb": true,
	"mode": true, "quality": true, "hwaccel": true, "max_transcodes": true,
	"used_gb": true, "max_gb": true, "failed_pages": true, "pages": true, "max": true,
	"added": true, "removed": true, "changed": true, "failed": true, "refreshed": true, "missed": true, "sent": true,
	"titles": true, "shows": true, "seasons": true, "lists": true, "rows": true, "sessions": true, "job_runs": true,
	"delivered": true, "already": true, "refused": true, "retrying": true, "count": true, "of": true, "asked": true,
	"arrivals": true, "approvals": true, "episodes": true, "gone": true,
	"applied": true, "version": true, "migration": true, "baseline": true,
}

// cleanAttr is a as the receiver gets it, or false for one it does not get.
func cleanAttr(ctx context.Context, a slog.Attr) (slog.Attr, bool) {
	switch a.Key {
	case "method":
		return slog.String(a.Key, methodOf(a.Value.String())), true
	case "route":
		if info := logging.FromContext(ctx); info != nil && info.Route != "" {
			return slog.String(a.Key, routeOf(info.Route)), true
		}
		return a, false
	}
	if !kept[a.Key] {
		return a, false
	}
	switch v := a.Value.Resolve(); v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, v.String()), true
	case slog.KindAny, slog.KindGroup:
		return a, false
	}
	return a, true
}

// Briefer is an error that says what failed in words fixed in the code
// (which service, which status), without its text: that can be another
// server's answer or a tool's output.
type Briefer interface {
	error
	Brief() string
}

// Panic is a panic recovered in a job, as the job's error.
type Panic struct{ Said, Stack string }

func (p *Panic) Error() string { return "panic: " + p.Said + "\n" + p.Stack }

// fixed are the errors known by themselves, not by a type; their words are
// Go's and pgx's own.
var fixed = []error{context.Canceled, context.DeadlineExceeded, io.EOF, io.ErrUnexpectedEOF, pgx.ErrNoRows}

// describe is what is sent of an error, from the outside in: its Go types,
// and the few words that are certainly fixed (Postgres' code and
// constraint, the system's own, a mail server's code, a Brief). Its text is
// never sent: nothing in it tells a title or a name from other words. The
// printed line has it, with the same trace_id. The stack is a job's panic's.
func describe(err error) (said, stack string) {
	var parts []string
	var walk func(error)
	walk = func(err error) {
		part := fmt.Sprintf("%T", err)
		switch e := err.(type) {
		case *Panic:
			part, stack = panicText(e.Said), frames(e.Stack)
		case Briefer:
			part = e.Brief()
		case *pgconn.PgError:
			part = "Postgres error " + e.Code
			if e.ConstraintName != "" {
				part += " (" + e.ConstraintName + ")"
			}
		case *textproto.Error:
			part = "the mail server answered " + strconv.Itoa(e.Code)
		case syscall.Errno:
			part = e.Error()
		default:
			if slices.Contains(fixed, err) {
				part = err.Error()
			} else if strings.HasPrefix(part, "*errors.") || strings.HasPrefix(part, "*fmt.") {
				part = "" // only text, or a wrapping
			}
		}
		if part != "" && !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
		switch e := err.(type) {
		case interface{ Unwrap() error }:
			if inner := e.Unwrap(); inner != nil {
				walk(inner)
			}
		case interface{ Unwrap() []error }:
			for _, inner := range e.Unwrap() {
				if inner != nil {
					walk(inner)
				}
			}
		}
	}
	walk(err)
	if len(parts) == 0 {
		return "error", ""
	}
	return strings.Join(parts, ": "), stack
}

// panicText is what a panic said when Go itself said it (an index out of
// range, a nil pointer); anything else is a value, which can be anything.
func panicText(s string) string {
	if strings.HasPrefix(s, "runtime error: ") {
		return s
	}
	return "panic"
}
