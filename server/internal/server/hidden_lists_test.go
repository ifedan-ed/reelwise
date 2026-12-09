package server_test

// Lists hidden from a profile (migration 0039): any title in a hidden list
// is left out of every read on that profile and cannot be opened or
// played, even when it is in another list too; with a kid's age limit, a
// title either hides is hidden. Only a grown-up sets it, only to lists of
// the account or the install, and a deleted list leaves every setting.
//
// The fake TMDB's certifications (fakes.Cert): ids divisible by 4 are for
// everyone, other even ids for 8 and up, odd ids for adults. The kid here
// is up to 10, so movie 124 is within its age and movie 125 is not.

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"movienight/server/internal/profiles"
	"movienight/server/internal/testenv"
)

// hiddenSetup is an account with a grown-up's profile (Ada) and a kid's
// (Mia, up to 10), both hiding the owner's list "Not here" (movie 124 and
// 777, movie 603, show 1400) and the install's list "Catalog hidden" (movie
// 130). Movie 124 is also in the install's list "Catalog shown", which
// nobody hides.
type hiddenSetup struct {
	f                   *family
	owner, ada, mia     int32
	notHere, catHidden  int32
	catShown, otherAcct int32
	smart               int32
	hidden              []string // keys the two lists hide
	ageOnly             string   // hidden from Mia by her age alone
}

func newHiddenSetup(t *testing.T) *hiddenSetup {
	t.Helper()
	f := newFamily(t)
	f.s.SeedLibrary(t) // movie 603 and show 1399 are in the library
	c := f.browser
	h := &hiddenSetup{f: f, hidden: []string{"movie:124", "movie:777", "movie:603", "movie:130", "tv:1400"}, ageOnly: "movie:125"}
	_ = f.s.Pool.QueryRow(context.Background(), `SELECT id FROM users WHERE username = 'owner'`).Scan(&h.owner)
	h.ada = f.add(t, c, `{"name":"Ada","colour":"blue","avatar":"fox"}`).ID
	h.mia = f.add(t, c, `{"name":"Mia","colour":"pink","avatar":"cat","kid":true,"max_age":10,"requests":"off"}`).ID

	var made struct {
		ID int32 `json:"id"`
	}
	r := c.Do(t, "POST", "/api/v1/lists", `{"name":"Not here"}`)
	ok(t, r, 200)
	r.JSON(t, &made)
	h.notHere = made.ID
	for _, it := range []string{`{"media_type":"movie","tmdb_id":124}`, `{"media_type":"movie","tmdb_id":777}`,
		`{"media_type":"movie","tmdb_id":603}`, `{"media_type":"tv","tmdb_id":1400}`} {
		ok(t, c.Do(t, "POST", fmt.Sprintf("/api/v1/lists/%d/items", h.notHere), it), 200)
	}
	r = c.Do(t, "POST", "/api/v1/lists/smart", `{"name":"Smart","filters":{}}`)
	ok(t, r, 200)
	r.JSON(t, &made)
	h.smart = made.ID
	catalog := func(name string, ids ...int) int32 {
		var id int32
		if err := f.s.Pool.QueryRow(context.Background(), `INSERT INTO lists (name, kind, source, created_at)
			VALUES ($1, 'list', 'copy', now()) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		for i, m := range ids {
			f.s.Exec(t, `INSERT INTO list_items (list_id, media_type, tmdb_id, position, added_at) VALUES ($1, 'movie', $2, $3, now())`, id, m, i)
		}
		return id
	}
	h.catHidden = catalog("Catalog hidden", 130)
	h.catShown = catalog("Catalog shown", 124, 128)
	// Another account's list, which this one can never name.
	stranger := makeUser(t, f.s, "stranger", pw)
	_ = f.s.Pool.QueryRow(context.Background(), `INSERT INTO lists (name, kind, source, created_at, owner_id)
		VALUES ('Theirs', 'list', 'app', now(), $1) RETURNING id`, stranger.ID).Scan(&h.otherAcct)

	for _, p := range []int32{h.ada, h.mia} {
		ok(t, c.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/hidden-lists", p),
			fmt.Sprintf(`{"lists":[%d,%d]}`, h.notHere, h.catHidden)), 200)
	}
	// What the reads below look at: history, a part-watched film and
	// requests, made on each profile.
	for _, u := range []int32{h.owner, h.ada, h.mia} {
		for _, m := range []int{124, 128} {
			f.s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, title, watched_at, source)
				VALUES ($1, 'movie', $2, 'Film', now() - interval '1 day', 'manual')`, u, m)
			f.s.Exec(t, `INSERT INTO watch_progress (user_id, key, media_type, tmdb_id, title, position_s, duration_s, state, updated_at)
				VALUES ($1, $2, 'movie', $3, 'Film', 600, 6000, 'stopped', now())`, u, fmt.Sprintf("movie:%d", m), m)
		}
	}
	f.s.Exec(t, `INSERT INTO requests (user_id, media_type, tmdb_id, status, created_at) VALUES ($1, 'movie', 124, 'dry_run', now()),
		($1, 'movie', 128, 'dry_run', now())`, h.owner)
	return h
}

// read is one read the apps make, and the title keys it shows.
type read struct {
	name string
	keys func(t *testing.T, c *testenv.Client) []string
}

// keysIn is every "key" a JSON answer holds, anywhere in it, and every
// poster path read as the key it was made from (the fakes' "/p<id>.jpg":
// collage posters carry no key).
func keysIn(t *testing.T, r *testenv.Response) []string {
	t.Helper()
	if r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Body)
	}
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if k, ok := x["key"].(string); ok {
				out = append(out, k)
			}
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		case string:
			var id int
			if _, err := fmt.Sscanf(x, "/p%d.jpg", &id); err == nil && strings.HasSuffix(x, ".jpg") {
				out = append(out, fmt.Sprintf("poster:%d", id))
			}
		}
	}
	var v any
	r.JSON(t, &v)
	walk(v)
	return out
}

func readKeys(path string) func(t *testing.T, c *testenv.Client) []string {
	return func(t *testing.T, c *testenv.Client) []string { return keysIn(t, c.Do(t, "GET", path, nil)) }
}

func (h *hiddenSetup) reads() []read {
	return []read{
		{"Home", readKeys("/api/v1/home")},
		{"Home's banner", readKeys("/api/v1/hero")},
		{"Up next", readKeys("/api/v1/rows/continue")},
		{"Discover", readKeys("/api/v1/discover?media=movie")},
		{"search", readKeys("/api/v1/search?q=some+film")},
		{"a person's page", readKeys("/api/v1/person/5")},
		{"recommendations", readKeys("/api/v1/title/movie/122/related")},
		{"a list both hide and show", readKeys(fmt.Sprintf("/api/v1/lists/%d", h.catShown))},
		{"the Lists tab", readKeys("/api/v1/lists")},
		{"history", readKeys("/api/v1/history")},
		{"requests", readKeys("/api/v1/requests")},
		{"rate prompt", readKeys("/api/v1/rate-prompt")},
		{"poster fill", func(t *testing.T, c *testenv.Client) []string {
			var out struct {
				Titles map[string]any `json:"titles"`
			}
			r := c.Do(t, "POST", "/api/v1/titles/fill", `{"keys":["movie:124","movie:125","movie:128","movie:130"]}`)
			ok(t, r, 200)
			r.JSON(t, &out)
			var keys []string
			for k := range out.Titles {
				keys = append(keys, k)
			}
			return keys
		}},
	}
}

// poster is the key keysIn gives a key's fake poster.
func poster(key string) string { return "poster:" + key[strings.Index(key, ":")+1:] }

func TestHiddenListsHideTheirTitlesOnEveryRead(t *testing.T) {
	h := newHiddenSetup(t)
	c := h.f.browser
	seen := map[int32]map[string]bool{} // profile -> every key any read showed
	for _, p := range []struct {
		name string
		id   int32
	}{{"owner", h.owner}, {"Ada", h.ada}, {"Mia", h.mia}} {
		mustPick(t, c, p.id, "")
		seen[p.id] = map[string]bool{}
		for _, rd := range h.reads() {
			t.Run(p.name+"/"+rd.name, func(t *testing.T) {
				keys := rd.keys(t, c)
				for _, k := range keys {
					seen[p.id][k] = true
				}
				if p.id == h.owner {
					return // the control: hides nothing
				}
				for _, k := range keys {
					if slices.Contains(h.hidden, k) || slices.Contains(h.hidden, "movie:"+strings.TrimPrefix(k, "poster:")) {
						t.Errorf("%s shows %s on %s's profile", rd.name, k, p.name)
					}
					if p.id == h.mia && (k == h.ageOnly || k == poster(h.ageOnly)) {
						t.Errorf("%s shows %s, above Mia's age limit", rd.name, k)
					}
				}
			})
		}
	}
	// The checks above mean something only if the reads do show these
	// titles to someone: the owner hides nothing.
	for _, k := range []string{"movie:124", "movie:777", "movie:603", "movie:130", h.ageOnly} {
		if !seen[h.owner][k] && !seen[h.owner][poster(k)] {
			t.Errorf("no read showed %s even to the owner: the test proves nothing for it", k)
		}
	}
	// A grown-up who hides lists still sees what only a kid's age hides,
	// and both see a title of a list nobody hides.
	if !seen[h.ada][h.ageOnly] {
		t.Errorf("Ada lost %s, which only a kid's age limit hides", h.ageOnly)
	}
	for _, p := range []int32{h.ada, h.mia} {
		if !seen[p]["movie:128"] {
			t.Errorf("profile %d lost movie 128, in no hidden list", p)
		}
	}
}

func TestAHiddenTitleCannotBeOpenedOrPlayed(t *testing.T) {
	h := newHiddenSetup(t)
	c := h.f.browser
	routes := []struct{ method, path, body string }{
		{"GET", "/api/v1/title/movie/124", ""},
		{"GET", "/api/v1/title/movie/124/status", ""},
		{"GET", "/api/v1/title/movie/124/related", ""},
		{"GET", "/api/v1/title/movie/124/play", ""},
		{"POST", "/api/v1/title/movie/124/watch", `{"caps":{}}`},
		{"GET", "/api/v1/title/movie/124/subtitles", ""},
		{"POST", "/api/v1/title/movie/124/watchlist", ""},
		{"POST", "/api/v1/title/movie/124/request", ""},
		{"GET", "/api/v1/title/movie/603/play", ""}, // in the library
		{"POST", "/api/v1/title/movie/603/watch", `{"caps":{}}`},
		{"GET", "/api/v1/title/tv/1400", ""},
		{"GET", "/api/v1/title/tv/1400/season/1", ""},
		{"POST", "/api/v1/title/tv/1400/request", `{"episodes":[{"season":1,"episode":1}]}`},
	}
	for _, p := range []struct {
		name string
		id   int32
	}{{"Ada", h.ada}, {"Mia", h.mia}} {
		mustPick(t, c, p.id, "")
		for _, rt := range routes {
			var body any
			if rt.body != "" {
				body = rt.body
			}
			r := c.Do(t, rt.method, rt.path, body)
			if r.StatusCode != http.StatusForbidden || !strings.Contains(r.Body, profiles.MsgNotForProfile) {
				t.Errorf("%s %s on %s's profile: %d %s", rt.method, rt.path, p.name, r.StatusCode, r.Body)
			}
		}
		// A hidden list itself is gone too, even by its address.
		if r := c.Do(t, "GET", fmt.Sprintf("/api/v1/lists/%d", h.catHidden), nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("a hidden list opened on %s's profile: %d", p.name, r.StatusCode)
		}
	}
	// Either rule hides: Mia can open neither a title of a hidden list
	// within her age nor one above her age in no hidden list; Ada opens
	// the second.
	mustPick(t, c, h.mia, "")
	ok(t, c.Do(t, "GET", "/api/v1/title/movie/128", nil), 200)
	if r := c.Do(t, "GET", "/api/v1/title/movie/125", nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("Mia opened a title above her age: %d", r.StatusCode)
	}
	mustPick(t, c, h.ada, "")
	ok(t, c.Do(t, "GET", "/api/v1/title/movie/125", nil), 200)

	// Shown again as soon as nothing is hidden.
	mustPick(t, c, h.owner, "")
	ok(t, c.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/hidden-lists", h.ada), `{"lists":[]}`), 200)
	mustPick(t, c, h.ada, "")
	ok(t, c.Do(t, "GET", "/api/v1/title/movie/124", nil), 200)
	ok(t, c.Do(t, "GET", fmt.Sprintf("/api/v1/lists/%d", h.catHidden), nil), 200)
}

func TestOnlyAGrownUpHidesListsAndOnlyTheAccountsOrTheInstalls(t *testing.T) {
	h := newHiddenSetup(t)
	c := h.f.browser
	path := fmt.Sprintf("/api/v1/profiles/%d/hidden-lists", h.mia)

	var got struct {
		Items []struct {
			ID     int32  `json:"id"`
			Name   string `json:"name"`
			By     string `json:"by"`
			Hidden bool   `json:"hidden"`
		} `json:"items"`
	}
	r := c.Do(t, "GET", path, nil)
	ok(t, r, 200)
	r.JSON(t, &got)
	var names []string
	for _, it := range got.Items {
		names = append(names, fmt.Sprintf("%s/%s/%v", it.Name, it.By, it.Hidden))
	}
	// The account's hand-made lists first, then the install's; never a
	// smart list (it holds no titles) or another account's.
	if want := "Not here/Owner/true,Catalog hidden//true,Catalog shown//false"; strings.Join(names, ",") != want {
		t.Fatalf("the lists offered: %s, want %s", strings.Join(names, ","), want)
	}

	for _, body := range []string{
		fmt.Sprintf(`{"lists":[%d]}`, h.otherAcct),
		fmt.Sprintf(`{"lists":[%d]}`, h.smart),
		`{"lists":[999999]}`,
		fmt.Sprintf(`{"lists":[%d,%d]}`, h.catShown, h.otherAcct), // not half of it either
	} {
		if r := c.Do(t, "PUT", path, body); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, r.StatusCode, r.Body)
		}
	}
	if hidden := hiddenOf(t, h, h.mia); !slices.Equal(hidden, sortedIDs(h.notHere, h.catHidden)) {
		t.Fatalf("a refused change changed the setting: %v", hidden)
	}
	// Another account's profile is no profile of this one.
	stranger := int32(0)
	_ = h.f.s.Pool.QueryRow(context.Background(), `SELECT id FROM users WHERE username = 'stranger'`).Scan(&stranger)
	if r := c.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/hidden-lists", stranger), `{"lists":[]}`); r.StatusCode != http.StatusNotFound {
		t.Errorf("another account's profile: %d %s", r.StatusCode, r.Body)
	}
	// Never from a kid's profile, not even its own setting.
	mustPick(t, c, h.mia, "")
	for _, m := range []string{"GET", "PUT"} {
		var body any
		if m == "PUT" {
			body = `{"lists":[]}`
		}
		if r := c.Do(t, m, path, body); r.StatusCode != http.StatusForbidden {
			t.Errorf("%s from the kid's profile: %d %s", m, r.StatusCode, r.Body)
		}
	}
}

func TestADeletedListLeavesEveryProfilesSetting(t *testing.T) {
	h := newHiddenSetup(t)
	ok(t, h.f.browser.Do(t, "DELETE", fmt.Sprintf("/api/v1/lists/%d", h.notHere), nil), 200)
	for _, p := range []int32{h.ada, h.mia} {
		if hidden := hiddenOf(t, h, p); !slices.Equal(hidden, []int32{h.catHidden}) {
			t.Fatalf("profile %d still hides a deleted list: %v", p, hidden)
		}
	}
	// A profile deleted with lists of its own (the cascade) is fine too.
	ok(t, h.f.browser.Do(t, "PUT", fmt.Sprintf("/api/v1/profiles/%d/hidden-lists", h.mia), fmt.Sprintf(`{"lists":[%d]}`, h.catShown)), 200)
	h.f.s.Exec(t, `INSERT INTO lists (name, kind, source, created_at, owner_id) VALUES ('Ada''s', 'list', 'app', now(), $1)`, h.ada)
	ok(t, h.f.browser.Do(t, "DELETE", fmt.Sprintf("/api/v1/profiles/%d", h.ada), nil), 200)
	if hidden := hiddenOf(t, h, h.mia); !slices.Equal(hidden, []int32{h.catShown}) {
		t.Fatalf("%v", hidden)
	}
}

func hiddenOf(t *testing.T, h *hiddenSetup, profile int32) []int32 {
	t.Helper()
	var out []int32
	if err := h.f.s.Pool.QueryRow(context.Background(), `SELECT hidden_lists FROM users WHERE id = $1`, profile).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func sortedIDs(ids ...int32) []int32 {
	slices.Sort(ids)
	return ids
}

// The guard asks one indexed question per title route, and only for a
// profile that hides lists: never a scan of list_items.
func TestAHiddenTitleIsOneIndexProbe(t *testing.T) {
	h := newHiddenSetup(t)
	plan := h.f.s.Explain(t, `SELECT EXISTS (SELECT 1 FROM list_items
		WHERE list_id = ANY($1::integer[]) AND media_type = $2 AND tmdb_id = $3)`, []int32{h.notHere, h.catHidden}, "movie", 124)
	if strings.Contains(plan, "Seq Scan") || !strings.Contains(plan, "uq_list_item") {
		t.Fatalf("not the unique index:\n%s", plan)
	}
}
