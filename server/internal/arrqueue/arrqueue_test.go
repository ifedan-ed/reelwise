package arrqueue_test

// The request queue against the fake Radarr and Sonarr made slow, hung or
// failing: a request is answered at once and kept, whatever they do, and
// reaches them once they answer.

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
)

// busy is how slow Radarr was on 2026-12-07 (13 to 19 s a call).
const busy = 15 * time.Second

// fast is how long a press may take with Radarr busy: the request is only
// written down.
const fast = time.Second

func live(t *testing.T) (*testenv.Server, *testenv.Fakes) {
	t.Helper()
	ev := testbase.BaseEnv(t)
	ev["DRY_RUN"] = "false"
	return testenv.StartFaked(t, ev)
}

// press is one press of Request: its answer and how long it took.
func press(t *testing.T, c *testenv.Client, path string, body ...string) (map[string]any, time.Duration) {
	t.Helper()
	var b any
	if len(body) > 0 {
		b = body[0]
	}
	start := time.Now()
	r := c.Do(t, "POST", path, b)
	took := time.Since(start)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("POST %s: %d %s", path, r.StatusCode, r.Body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(r.Body), &out); err != nil {
		t.Fatal(err)
	}
	return out, took
}

type row struct {
	n          int
	pending    bool
	status     string
	attempts   int
	seasons    string
	nextTryAt  *time.Time
	errorShown *string
}

// requestRow is the one request kept for a title (n: how many there are).
func requestRow(t *testing.T, s *testenv.Server, tmdb int) row {
	t.Helper()
	var r row
	ctx := context.Background()
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM requests WHERE tmdb_id = $1`, tmdb).Scan(&r.n)
	if r.n == 0 {
		return r
	}
	err := s.Pool.QueryRow(ctx, `SELECT pending, status, attempts, seasons::text, next_try_at, error
		FROM requests WHERE tmdb_id = $1 ORDER BY id DESC LIMIT 1`, tmdb).
		Scan(&r.pending, &r.status, &r.attempts, &r.seasons, &r.nextTryAt, &r.errorShown)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// due makes every pending request due now (the backoff's wait passed).
func due(t *testing.T, s *testenv.Server) {
	t.Helper()
	s.Exec(t, `UPDATE requests SET next_try_at = now() WHERE pending`)
}

func TestARequestIsAnsweredAtOnceWhileRadarrIsBusyAndReachesItAfter(t *testing.T) {
	s, f := live(t)
	alice := s.Client("alice", true)
	f.Radarr.Slow(busy)
	r, took := press(t, alice, "/api/v1/title/movie/419635/request")
	if took > fast {
		t.Fatalf("the press waited %v on a busy Radarr", took)
	}
	t.Logf("press with Radarr answering in %v: %v", busy, took)
	if r["state"].(map[string]any)["request"] != "pending" || r["already"] != false {
		t.Fatal(r)
	}
	// Kept at once, before Radarr answered anything.
	if got := requestRow(t, s, 419635); got.n != 1 || !got.pending || got.status != "requested" {
		t.Fatalf("%+v", got)
	}
	// The title page says "Requested" from it, at once too.
	start := time.Now()
	st := s.Client("bob", true).Do(t, "GET", "/api/v1/title/movie/419635/status", nil).Map(t)
	if time.Since(start) > fast || st["request"] != "pending" {
		t.Fatal(time.Since(start), st)
	}
	// Radarr answers again: the hand-over under way finishes, and Radarr
	// has the film, monitored and searched for.
	f.Radarr.Slow(0)
	s.App.RW.Settle()
	if m := f.Radarr.Movie(419635); m == nil || m["monitored"] != true {
		t.Fatal(f.Radarr.Calls())
	}
	if got := requestRow(t, s, 419635); got.n != 1 || got.pending || got.status != "requested" {
		t.Fatalf("%+v", got)
	}
}

func TestPressingAgainAndAgainIsOneRequest(t *testing.T) {
	s, f := live(t)
	alice := s.Client("alice", true)
	f.Radarr.Slow(busy)
	// Twelve presses, as the TV got on 2026-12-07, some at the same time.
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, took := press(t, alice, "/api/v1/title/movie/4104/request"); took > fast {
				t.Errorf("a press took %v", took)
			}
		}()
	}
	wg.Wait()
	if got := requestRow(t, s, 4104); got.n != 1 {
		t.Fatalf("%d requests kept for one title", got.n)
	}
	f.Radarr.Slow(0)
	s.App.RW.Settle()
	due(t, s)
	if _, err := s.App.RW.Requests.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := f.Radarr.Count("POST /api/v3/movie"); n != 1 {
		t.Fatalf("the film was added %d times: %v", n, f.Radarr.Calls())
	}
	if got := requestRow(t, s, 4104); got.n != 1 || got.pending {
		t.Fatalf("%+v", got)
	}
}

func TestAShowsSeasonsAskedBeforeItWentAreOneRequest(t *testing.T) {
	s, f := live(t)
	alice := s.Client("alice", true)
	f.Sonarr.Fail("/api/v3/series/lookup", http.StatusBadGateway)
	press(t, alice, "/api/v1/title/tv/1399/request", `{"seasons": [2]}`)
	s.App.RW.Settle()
	press(t, alice, "/api/v1/title/tv/1399/request", `{"seasons": [3]}`)
	s.App.RW.Settle()
	if got := requestRow(t, s, 1399); got.n != 1 || !got.pending || got.seasons != "{2,3}" {
		t.Fatalf("%+v", got)
	}
	// "Request all" after: the whole show.
	press(t, alice, "/api/v1/title/tv/1399/request")
	s.App.RW.Settle()
	if got := requestRow(t, s, 1399); got.n != 1 || got.seasons != "{}" {
		t.Fatalf("%+v", got)
	}
	// Sonarr back: the whole show goes, once.
	f.Sonarr.Override("/api/v3/series/lookup", nil)
	due(t, s)
	if _, err := s.App.RW.Requests.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	show := f.Sonarr.Show(1399)
	if show == nil || f.Sonarr.Count("POST /api/v3/series") != 1 {
		t.Fatal(f.Sonarr.Calls())
	}
	for _, x := range show["seasons"].([]any) {
		season := x.(map[string]any)
		if (season["seasonNumber"].(float64) > 0) != (season["monitored"] == true) {
			t.Fatal(season)
		}
	}
}

func TestAFailedTryIsTriedAgainLaterUntilRadarrTakesIt(t *testing.T) {
	s, f := live(t)
	alice := s.Client("alice", true)
	f.Radarr.Fail("POST /api/v3/movie", http.StatusInternalServerError)
	press(t, alice, "/api/v1/title/movie/646453/request")
	s.App.RW.Settle()
	got := requestRow(t, s, 646453)
	if !got.pending || got.attempts != 1 || got.nextTryAt == nil || time.Until(*got.nextTryAt) < 20*time.Second ||
		got.errorShown == nil {
		t.Fatalf("not waiting for its next try: %+v", got)
	}
	// Not due yet: a run leaves it alone.
	if sum, err := s.App.RW.Requests.Run(context.Background()); err != nil || sum.Did() {
		t.Fatal(sum, err)
	}
	// Still failing when due: the wait grows.
	due(t, s)
	if sum, err := s.App.RW.Requests.Run(context.Background()); err != nil || sum.Retrying != 1 {
		t.Fatal(sum, err)
	}
	if got := requestRow(t, s, 646453); got.attempts != 2 || time.Until(*got.nextTryAt) < 50*time.Second {
		t.Fatalf("%+v", got)
	}
	// Radarr takes it at the next due try.
	f.Radarr.Override("POST /api/v3/movie", nil)
	due(t, s)
	if sum, err := s.App.RW.Requests.Run(context.Background()); err != nil || sum.Delivered != 1 {
		t.Fatal(sum, err)
	}
	if got := requestRow(t, s, 646453); got.pending || got.status != "requested" || got.errorShown != nil || f.Radarr.Movie(646453) == nil {
		t.Fatalf("%+v", got)
	}
}

func TestATryThatTimedOutAfterRadarrAddedTheFilmIsStillTheRequest(t *testing.T) {
	s, f := live(t)
	alice := s.Client("alice", true)
	// Radarr added the film but the answer never came back in time.
	f.Radarr.Fail("POST /api/v3/movie", http.StatusGatewayTimeout)
	press(t, alice, "/api/v1/title/movie/550/request")
	s.App.RW.Settle()
	f.Radarr.Override("POST /api/v3/movie", nil)
	f.Radarr.Have(550, false, true)
	due(t, s)
	if sum, err := s.App.RW.Requests.Run(context.Background()); err != nil || sum.Delivered != 1 {
		t.Fatal(sum, err)
	}
	// Radarr says it has it: after a failed try that is this request's own
	// doing, so it is kept (on a first try it would be "already").
	if got := requestRow(t, s, 550); got.n != 1 || got.pending || got.status != "requested" {
		t.Fatalf("%+v", got)
	}
}
