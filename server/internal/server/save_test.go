package server_test

// "Save offline" of the phone apps: a copy to keep, and what was watched of
// it without a connection told afterwards.

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/testenv"
)

type savedCopy struct {
	Watch   libWatch `json:"watch"`
	Size    int64    `json:"size_bytes"`
	Parts   int      `json:"parts"`
	PartURL string   `json:"part_url"`
}

const phoneCaps = `"caps":{"direct_containers":["mp4","mkv","avi"],"direct_video":["h264","mpeg4"],"direct_audio":["aac","mp3"],"hls_video":["h264"],"hls_audio":["aac","mp3"]}`

func saveCopy(t *testing.T, c *testenv.Client, path, caps, extra string) savedCopy {
	t.Helper()
	return decode[savedCopy](t, want(t, c.Do(t, "POST", path+"/save", "{"+caps+extra+"}"), 200))
}

func TestSaveACopy(t *testing.T) {
	f := startLibraries(t)
	alice := f.s.Client("alice", true)
	uid := userID(t, f.s, "alice")

	// The phone plays the file: the file itself, all of it.
	film := filepath.Join(f.films, "Box Film (2002) [tmdbid-604]", "Box Film (2002).mkv")
	raw, err := os.ReadFile(film)
	if err != nil {
		t.Fatal(err)
	}
	s := saveCopy(t, alice, "/api/v1/title/movie/604", phoneCaps, "")
	if s.Parts != 0 || s.Watch.Mode != "direct" || s.Size != int64(len(raw)) {
		t.Fatalf("%+v", s)
	}
	if _, b := get(t, alice, s.Watch.URL); string(b) != string(raw) {
		t.Fatalf("%d bytes of %d", len(b), len(raw))
	}

	// One that has to be converted comes in parts, with its subtitles.
	s = saveCopy(t, alice, "/api/v1/title/movie/605", chromeCaps, "")
	if s.Parts != 1 || !strings.Contains(s.PartURL, "/save/{n}.mp4") || len(s.Watch.Subtitles) != 3 || s.Size <= 0 {
		t.Fatalf("%+v", s)
	}
	_, b := get(t, alice, strings.Replace(s.PartURL, "{n}", "0", 1))
	if len(b) < 10000 || string(b[4:8]) != "ftyp" {
		t.Fatalf("a part of %d bytes", len(b))
	}
	// A smaller one.
	if q := saveCopy(t, alice, "/api/v1/title/movie/604", phoneCaps, `,"quality":"480p"`); q.Watch.Title == "" {
		t.Fatalf("%+v", q)
	}

	// Going on after the ticket ran out keeps the play; another film's
	// ticket doesn't.
	again := saveCopy(t, alice, "/api/v1/title/movie/605", chromeCaps, `,"replace":"`+s.Watch.Ticket+`"`)
	if again.Watch.PlayID != s.Watch.PlayID || again.Parts != s.Parts {
		t.Fatalf("%+v", again.Watch)
	}
	want(t, alice.Do(t, "POST", "/api/v1/title/movie/604/save", "{"+phoneCaps+`,"replace":"`+s.Watch.Ticket+`"}`), http.StatusGone)
	want(t, f.s.Client("bob", true).Do(t, "POST", "/api/v1/title/movie/605/save", "{"+chromeCaps+`,"replace":"`+s.Watch.Ticket+`"}`), http.StatusGone)

	// What isn't in the libraries can't be saved, and saving is no play.
	want(t, alice.Do(t, "POST", "/api/v1/title/movie/999/save", "{"+phoneCaps+"}"), 422)
	want(t, f.s.Client("", true).Do(t, "POST", "/api/v1/title/movie/604/save", "{"+phoneCaps+"}"), 401)
	if n := count(t, f.s, "SELECT count(*) FROM play_sessions WHERE user_id = $1", uid); n != 0 {
		t.Fatalf("saving opened %d plays", n)
	}
}

func savedPlay(t *testing.T, c *testenv.Client, path, id string, pos float64, at time.Time, extra string) bool {
	t.Helper()
	return decode[struct{ Watched bool }](t, want(t, c.Do(t, "POST", path+"/saved-play",
		fmt.Sprintf(`{"id":"%s","position_s":%v,"duration_s":7000,"at":"%s"%s}`, id, pos, at.Format(time.RFC3339), extra)), 200)).Watched
}

func TestSavedCopyWatchedOffline(t *testing.T) {
	f := startLibraries(t)
	alice := f.s.Client("alice", true)
	uid := userID(t, f.s, "alice")
	const film = "/api/v1/title/movie/604"
	place := func(q string) (float64, string) {
		p := decode[struct {
			Position float64 `json:"position_s"`
			At       string  `json:"at"`
		}](t, want(t, alice.Do(t, "GET", film+"/saved-play"+q, nil), 200))
		return p.Position, p.At
	}
	now := time.Now().UTC().Truncate(time.Second)
	if p, at := place(""); p != 0 || at != "" {
		t.Fatalf("%v %q before anything", p, at)
	}
	if savedPlay(t, alice, film, "view-0001", 600, now.Add(-2*time.Hour), "") {
		t.Fatal("a stop part way counted as watched")
	}
	if p, at := place(""); p != 600 || !strings.HasPrefix(at, now.Add(-2*time.Hour).Format("2006-01-02T15:04:05")) {
		t.Fatalf("%v %q", p, at)
	}
	// An older place never goes over a newer one.
	savedPlay(t, alice, film, "view-0002", 300, now.Add(-3*time.Hour), "")
	if p, _ := place(""); p != 600 {
		t.Fatalf("an older place won: %v", p)
	}
	// To the end: watched when it was, once however often it is told.
	end := now.Add(-time.Hour)
	for range 2 {
		if !savedPlay(t, alice, film, "view-0003", 6990, end, "") {
			t.Fatal("the end is not watched")
		}
	}
	if n := count(t, f.s, "SELECT count(*) FROM history WHERE user_id = $1 AND tmdb_id = 604 AND watched_at = $2", uid, end); n != 1 {
		t.Fatalf("%d watches", n)
	}
	// The beginning, as of that end: a phone's older place gives way to it.
	if p, at := place(""); p != 0 || !strings.HasPrefix(at, end.Format("2006-01-02T15:04:05")) {
		t.Fatalf("after the end: %v %q", p, at)
	}
	// A place from before that end, told late, stays out.
	savedPlay(t, alice, film, "view-0004", 900, now.Add(-90*time.Minute), "")
	if p, _ := place(""); p != 0 {
		t.Fatalf("an old place came back: %v", p)
	}
	// A clock running ahead counts as now; the credits count as the end.
	if !savedPlay(t, alice, film, "view-0005", 6500, now.Add(48*time.Hour), `,"credits_s":6400`) {
		t.Fatal("the credits are not the end")
	}
	if n := count(t, f.s, "SELECT count(*) FROM history WHERE user_id = $1 AND watched_at > now()", uid); n != 0 {
		t.Fatal("a watch in the future")
	}

	// An episode, and a file of two.
	season := filepath.Join(f.shows, "Some Show (2011) [tmdbid-1399]", "Season 01")
	mediatest.H264MKV(t, filepath.Join(season, "Some Show - S01E03-E04.mkv"))
	f.scan(t)
	const show = "/api/v1/title/tv/1399"
	want(t, alice.Do(t, "POST", show+"/saved-play", `{"id":"view-0006","position_s":5,"duration_s":20,"at":"2026-01-01T00:00:00Z"}`), 422)
	savedPlay(t, alice, show, "view-0007", 6990, end, `,"season":1,"episode":3`)
	if n := count(t, f.s, "SELECT count(*) FROM history WHERE user_id = $1 AND tmdb_id = 1399 AND episode IN (3, 4)", uid); n != 2 {
		t.Fatalf("%d of the file's two episodes watched", n)
	}
	// Nobody else's.
	if n := count(t, f.s, "SELECT count(*) FROM history WHERE user_id <> $1", uid); n != 0 {
		t.Fatal("somebody else has a watch")
	}
}
