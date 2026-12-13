package home_test

// CATALOG_DISCOVERY off (the App Review demo): Home, its rows, the banner,
// "See all", Discover, title pages and MDBList's lists show the library's
// titles alone, and TMDB's lists are not even asked for.

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"movienight/server/internal/profiles"
	"movienight/server/internal/rw/lists"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/testenv/fakes"
)

func libraryOnly(t *testing.T) (*testenv.Server, *testenv.Fakes, *testenv.Client) {
	t.Helper()
	e := testbase.BaseEnv(t)
	e["CATALOG_DISCOVERY"] = "off"
	s, f := testenv.StartFaked(t, e)
	s.SeedLibrary(t)
	return s, f, s.Client("alice", true)
}

func cardKeys(cards []map[string]any) string {
	var out []string
	for _, c := range cards {
		out = append(out, c["key"].(string))
	}
	return strings.Join(out, ",")
}

func TestWithDiscoveryOffHomeOffersOnlyTheLibrarysRows(t *testing.T) {
	_, f, alice := libraryOnly(t)
	var asked atomic.Int32
	for _, p := range []string{"/trending/all/week", "/trending/movie/week", "/discover/movie", "/movie/upcoming"} {
		f.TMDB.Override(p, func(w http.ResponseWriter, _ *http.Request) {
			asked.Add(1)
			fakes.Reply(w, fakes.JSON{"results": []fakes.JSON{fakes.Movie(777)}, "total_pages": 1})
		})
	}
	want := map[string]string{
		"for_you": "continue,recent,watchlist,unwatched,favorites",
		"movies":  "continue,recent,watchlist",
		"shows":   "continue,recent,watchlist",
	}
	for tab, keys := range want {
		var got []string
		for _, r := range get(t, alice, "/api/v1/home?tab="+tab)["rows"].([]any) {
			got = append(got, r.(map[string]any)["key"].(string))
		}
		if strings.Join(got, ",") != keys {
			t.Errorf("%s: %v", tab, got)
		}
	}
	// A row the Home rows screen tries to turn on is not kept.
	r := alice.Do(t, "PUT", "/api/v1/home/config?tab=movies", `{"rows": [{"key": "trending", "on": true}]}`)
	if r.StatusCode != 200 || strings.Contains(r.Body, `"trending"`) {
		t.Fatal(r.StatusCode, r.Body)
	}
	// Asked for by name anyway: no titles.
	for _, key := range []string{"trending", "popular", "upcoming", "provider:8", "because", "ai"} {
		if row := alice.Do(t, "GET", "/api/v1/rows/"+key, nil); row.StatusCode != 200 || !strings.HasPrefix(row.Body, `{"rows":[]`) {
			t.Errorf("%s: %d %s", key, row.StatusCode, row.Body)
		}
	}
	for _, q := range []string{"key=trending", "key=popular&tab=movies", "key=recs:movie:603"} {
		if got := items(get(t, alice, "/api/v1/browse?"+q)); len(got) != 0 {
			t.Errorf("%s: %v", q, got)
		}
	}
	// The banner is the library alone; the library's own rows still fill.
	if got := cardKeys(items(get(t, alice, "/api/v1/hero"))); got != "tv:1399,movie:603" {
		t.Fatal(got)
	}
	if got := cardKeys(items(get(t, alice, "/api/v1/browse?key=recent"))); got != "tv:1399,movie:603" {
		t.Fatal(got)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("TMDB's lists were asked for %d times", n)
	}
}

func TestWithDiscoveryOffDiscoverBrowsesTheLibrary(t *testing.T) {
	_, _, alice := libraryOnly(t)
	cases := map[string]string{
		"/api/v1/discover":                             "movie:603",
		"/api/v1/discover?media=tv":                    "tv:1399",
		"/api/v1/discover?genre=35":                    "movie:603", // Comedy, as the fake says
		"/api/v1/discover?genre=27":                    "",          // Horror
		"/api/v1/discover?year_from=2001":              "",          // movie 603 is from 2000
		"/api/v1/discover?year_from=1990&year_to=2000": "movie:603",
		"/api/v1/discover?min_rating=7.5":              "",
		"/api/v1/discover?provider=8":                  "", // the library is on no streaming service
		"/api/v1/discover?page=2":                      "",
	}
	for path, want := range cases {
		d := get(t, alice, path)
		if got := cardKeys(items(d)); got != want || d["more"] != false {
			t.Errorf("%s: %q, more %v", path, got, d["more"])
		}
	}
}

func TestWithDiscoveryOffOnlyLibraryTitlesOpen(t *testing.T) {
	_, f, alice := libraryOnly(t)
	if r := alice.Do(t, "GET", "/api/v1/title/movie/604", nil); r.StatusCode != 404 || r.Map(t)["detail"] != profiles.MsgNotInLibrary {
		t.Fatal(r.StatusCode, r.Body)
	}
	if r := alice.Do(t, "POST", "/api/v1/title/movie/604/request", nil); r.StatusCode != 404 {
		t.Fatal(r.StatusCode, r.Body)
	}
	if r := alice.Do(t, "GET", "/api/v1/title/movie/603", nil); r.StatusCode != 200 || strings.Contains(r.Body, `"collection":{`) {
		t.Fatal(r.StatusCode, r.Body)
	}
	// "More like this": TMDB names 604 and 603; only the library's shows.
	f.TMDB.Override("/movie/603/recommendations", func(w http.ResponseWriter, _ *http.Request) {
		fakes.Reply(w, fakes.JSON{"results": []fakes.JSON{fakes.Movie(604), fakes.Movie(603)}, "total_pages": 1})
	})
	rel := get(t, alice, "/api/v1/title/movie/603/related")
	var recs []map[string]any
	for _, x := range rel["recommendations"].([]any) {
		recs = append(recs, x.(map[string]any))
	}
	if got := cardKeys(recs); got != "movie:603" {
		t.Fatal(got)
	}
	// MDBList's lists are titles from anywhere: not offered.
	ex := get(t, alice, "/api/v1/mdblist/lists")
	if len(ex["results"].([]any)) != 0 || ex["error"] != lists.MsgLibraryOnly {
		t.Fatal(ex)
	}
	if r := alice.Do(t, "POST", "/api/v1/mdblist/follow", `{"ref": "123"}`); r.StatusCode != 403 {
		t.Fatal(r.StatusCode, r.Body)
	}
}

// With the setting left alone (on), the same install shows TMDB's titles:
// the library-only paths above are taken for the setting alone.
func TestWithDiscoveryOnTitlesBeyondTheLibraryShow(t *testing.T) {
	s, _ := testenv.StartFaked(t, testbase.BaseEnv(t))
	s.SeedLibrary(t)
	alice := s.Client("alice", true)
	if r := alice.Do(t, "GET", "/api/v1/title/movie/604", nil); r.StatusCode != 200 {
		t.Fatal(r.StatusCode, r.Body)
	}
	if len(items(get(t, alice, "/api/v1/discover"))) == 0 || len(items(get(t, alice, "/api/v1/browse?key=trending"))) == 0 {
		t.Fatal("TMDB's titles are missing")
	}
}
