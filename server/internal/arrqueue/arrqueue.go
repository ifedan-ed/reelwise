// Package arrqueue hands requests to Radarr and Sonarr after they are kept,
// so asking never waits on them.
//
// Why: a request used to be sent while the person waited, and kept only
// once Radarr or Sonarr had taken it. On 2026-12-07 a download burst
// saturated their disks and every call took 13 to 19 s; the TV app gave up
// first, twelve presses of Request came back as errors, and nothing was
// requested. Now (migration 0038):
//
//  1. Add keeps the request at once as a pending row (one per profile and
//     title: pressing again, or asking for more seasons, merges into it),
//     and the person is answered "Requested" straight away;
//  2. Kick hands it over in the background of the API that kept it, at
//     once; the worker's "requests" job (Run, every minute) takes up
//     whatever is still due (Radarr was down, the API restarted);
//  3. a try Radarr or Sonarr refused for good (their 4xx: a folder they
//     can't write, a show TheTVDB doesn't know) ends the request as failed,
//     with their words, which the title page shows; anything else (no
//     answer, their 5xx, TMDB down for a show's TheTVDB id) is tried again
//     after a growing wait (Backoff), for as long as it takes.
//
// A try is claimed in Postgres first (ClaimRequest: counted, and pushed
// Lease ahead, with SKIP LOCKED), so the API replicas and the worker never
// hand one request over twice at once, and a try cut short by a restart is
// taken up again once its lease ends. What a request does in Radarr and
// Sonarr (films whole; shows by the seasons and episodes asked; a kid's
// once a grown-up approved it) is package arr's, unchanged.
package arrqueue

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/arr"
	"movienight/server/internal/asked"
	"movienight/server/internal/clients"
	"movienight/server/internal/store"
)

// Lease is how long a claimed try holds its request: longer than TryBound,
// so a try still under way is never taken by another claimer, and short
// enough that one that died (a restart mid-try) is taken up soon after.
const Lease = 3 * time.Minute

// TryBound bounds one hand-over. Adding a show for single episodes is the
// longest (a lookup, the add, up to arr.EpisodesWait for Sonarr to list
// the episodes, then monitoring and a search), each call within its own
// deadline (clients.DefaultTimeout).
const TryBound = 2 * time.Minute

// Backoff is the wait after each failed try (the last one repeated): soon
// at first (a Radarr busy for a minute), then seldom enough not to add load
// to one that is struggling.
var Backoff = []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute,
	15 * time.Minute, 30 * time.Minute, time.Hour}

// kickers is how many background runs Kick keeps going at once in one
// API: a request stuck on a slow Radarr does not hold up the next one (or
// Sonarr's), and a Radarr that is down gets no pile of callers. Claims keep
// them on separate requests.
const kickers = 3

// runMax bounds how many tries one Run makes (each claimed row is due; a
// failed one moves ahead, so a run ends long before this in practice).
const runMax = 200

// Adder hands one ask to Radarr or Sonarr (arr.Service.Add).
type Adder interface {
	Add(ctx context.Context, media string, tmdbID int, ask asked.Ask) (arr.Added, error)
}

// Queue is the request queue.
type Queue struct {
	q   *store.Queries
	arr Adder
	log *slog.Logger
	now func() time.Time

	// Kick runs up to kickers background Runs at once; a Kick while they
	// are all under way makes one run once more after (the new row may have
	// been written after its last claim).
	mu      sync.Mutex
	running int
	again   bool
	wg      sync.WaitGroup
}

// New makes the queue.
func New(q *store.Queries, a Adder, log *slog.Logger) *Queue {
	return &Queue{q: q, arr: a, log: log, now: time.Now}
}

// Ask is one request to keep: who asked (a kid's profile when a grown-up
// approved it, approvedBy then the grown-up), and what.
type Ask struct {
	UserID     int32
	ApprovedBy *int32
	Media      string
	TMDBID     int
	Ask        asked.Ask
}

// Add keeps a request to hand over, due now (or merges it into the
// profile's pending request for the title). It does not hand it over:
// Kick does, or the worker's job.
func (q *Queue) Add(ctx context.Context, a Ask) error {
	ss := make([]int32, len(a.Ask.Seasons))
	for i, n := range a.Ask.Seasons {
		ss[i] = int32(n)
	}
	_, err := q.q.QueueRequest(ctx, store.QueueRequestParams{UserID: a.UserID, ApprovedBy: a.ApprovedBy,
		MediaType: a.Media, TmdbID: int32(a.TMDBID), Seasons: ss, Episodes: asked.Encode(asked.Norm(a.Ask.Episodes))})
	return err
}

// Kick hands over what is due in the background, now, detached from ctx
// (the page that asked is answered already).
func (q *Queue) Kick(ctx context.Context) {
	q.mu.Lock()
	if q.running >= kickers {
		q.again = true
		q.mu.Unlock()
		return
	}
	q.running++
	q.wg.Add(1)
	q.mu.Unlock()
	go func() {
		defer q.wg.Done()
		ctx := context.WithoutCancel(ctx)
		for {
			if _, err := q.Run(ctx); err != nil {
				q.log.WarnContext(ctx, "handing requests to Radarr/Sonarr failed; the worker tries again", "err", err)
			}
			q.mu.Lock()
			if !q.again {
				q.running--
				q.mu.Unlock()
				return
			}
			q.again = false
			q.mu.Unlock()
		}
	}()
}

// Settle waits for the background runs Kick started (a shutdown, and the
// tests, so no run writes after its caller is gone).
func (q *Queue) Settle() { q.wg.Wait() }

// Summary is what one Run did.
type Summary struct {
	// Delivered: Radarr or Sonarr took them. Already: they had all of it
	// (not kept). Refused: they refused for good (kept as failed).
	// Retrying: failed tries, to be tried again.
	Delivered, Already, Refused, Retrying int
}

// Did reports whether the run touched anything (the worker logs only then).
func (s Summary) Did() bool { return s.Delivered+s.Already+s.Refused+s.Retrying > 0 }

// Run hands over every request due now, one at a time, and stops at the
// first try that fails for want of an answer (no use queueing more calls
// on a Radarr that is not answering: the next run goes on). The error is
// the database's only; a try's failure is the request's, recorded on it.
func (q *Queue) Run(ctx context.Context) (Summary, error) {
	var sum Summary
	for range runMax {
		row, err := q.q.ClaimRequest(ctx, int32(Lease/time.Second))
		if errors.Is(err, pgx.ErrNoRows) {
			return sum, nil
		}
		if err != nil {
			return sum, err
		}
		retry, err := q.try(ctx, row, &sum)
		if err != nil {
			return sum, err
		}
		if retry {
			return sum, nil
		}
	}
	return sum, nil
}

// try hands one claimed request over and records how it went; retry is
// true when it failed and will be tried again.
func (q *Queue) try(ctx context.Context, row store.ClaimRequestRow, sum *Summary) (retry bool, err error) {
	ask := asked.Ask{Episodes: asked.Decode(row.Episodes)}
	for _, n := range row.Seasons {
		ask.Seasons = append(ask.Seasons, int(n))
	}
	tctx, cancel := context.WithTimeout(ctx, TryBound)
	added, aerr := q.arr.Add(tctx, row.MediaType, int(row.TmdbID), ask)
	cancel()
	// Who asked, by numeric id, never what (docs/limits.md, "Logs").
	logged := []any{"request_id", row.ID, "user_id", row.UserID, "attempt", row.Attempts}
	var n int64
	switch {
	case aerr == nil && added.Already && row.Attempts == 1:
		// Nothing new was asked for: not kept, as before. Only on a first
		// try: after a failed one (a timeout after which Radarr did add the
		// film), "already" is likely this request's own doing.
		n, err = q.q.RequestDropped(ctx, store.RequestDroppedParams{ID: row.ID, Seasons: row.Seasons, Episodes: row.Episodes})
		if n > 0 {
			sum.Already++
			q.log.InfoContext(ctx, "request handed over: Radarr/Sonarr had it already", logged...)
		}
	case aerr == nil:
		kept := row.Episodes
		if len(ask.Episodes) > 0 && row.Attempts == 1 {
			// Only the episodes they did not want yet are this request.
			kept = asked.Encode(added.Episodes)
		}
		n, err = q.q.RequestDelivered(ctx, store.RequestDeliveredParams{ID: row.ID, Seasons: row.Seasons, Episodes: row.Episodes, Kept: kept})
		if n > 0 {
			sum.Delivered++
			q.log.InfoContext(ctx, "request handed over", logged...)
		}
	case refused(aerr):
		msg := aerr.Error()
		n, err = q.q.RequestRefused(ctx, store.RequestRefusedParams{ID: row.ID, Seasons: row.Seasons, Episodes: row.Episodes, Error: &msg})
		if n > 0 {
			sum.Refused++
			q.log.WarnContext(ctx, "request refused", append(logged, "err", aerr)...)
		}
	default:
		next := q.now().Add(wait(int(row.Attempts)))
		msg := aerr.Error()
		sum.Retrying++
		q.log.WarnContext(ctx, "request not handed over yet; trying again", append(logged, "next", next, "err", aerr)...)
		return true, q.q.RequestRetry(ctx, store.RequestRetryParams{ID: row.ID, NextTryAt: &next, Error: &msg})
	}
	if err != nil {
		return false, err
	}
	if n == 0 {
		// Pressed again meanwhile: the row asks for more than was handed
		// over. Tried again now, for the whole ask (what was handed over
		// already is "already" to Radarr and Sonarr, and harmless).
		now := q.now()
		return false, q.q.RequestRetry(ctx, store.RequestRetryParams{ID: row.ID, NextTryAt: &now})
	}
	return false, nil
}

// refused reports whether err is Radarr or Sonarr refusing the request for
// good: their own 4xx answer. Not a refusal: no answer or their 5xx (a 502
// from the client), a wrong API key (401/403: fixed in the settings, the
// queue goes on), a timeout or too many calls (408/429), and anything
// that isn't theirs (TMDB down while finding a show's TheTVDB id).
func refused(err error) bool {
	var ae *clients.ArrError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.Status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return ae.Status >= 400 && ae.Status < 500
}

// wait is the wait after the attempts-th failed try.
func wait(attempts int) time.Duration {
	i := min(max(attempts-1, 0), len(Backoff)-1)
	return Backoff[i]
}
