// Package userstate is a title's state as every card shows it: in the
// library, requested or downloading in Radarr or Sonarr (shared by everyone
// on the install, package arr), and the person's own watchlist, watches,
// rating and favourite.
//
// What changed from the Python, on purpose:
//
//   - Load reads the person's state for the titles on the page only, in one
//     query (StateForTitles), not their whole history, watchlist, ratings
//     and favourites plus the whole library on every request (the Python
//     did that once per Home row, ~12 times per Home view).
//   - Radarr's and Sonarr's status of every title lives in Valkey hashes
//     shared by all replicas (arr.Map), refreshed by one replica at a
//     time; a page reads only its own titles' fields (HMGET).
//   - A watch counted per day uses the person's zone (users.Location), not
//     UTC.
//
// Kid profiles (users.max_age set, migration 0026): every card a kid could
// see is built here, so the age limit is applied here, once, for Home, its
// rows, Discover, Browse, search, people, lists and recommendations alike.
// The same query that reads the state reads the titles' age ratings (one
// more branch of StateForTitles, skipped for everyone else), and a title
// whose rating is not known yet is read from TMDB now, a bounded number per
// page (KidAgeReads). A title still unknown, or without a rating, is left out.
//
// Lists hidden from a profile (users.hidden_lists, migration 0039) are
// applied in the same place: for a profile that hides lists, one more
// query (HiddenAmong) marks the page's titles that are in any of them, and
// Allowed leaves those out whatever else says. A kid's age limit and its
// hidden lists add up: a title either one hides is hidden. A profile that
// hides nothing (nearly all of them) runs no extra query.
package userstate

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"movienight/server/internal/agerating"
	"movienight/server/internal/arr"
	"movienight/server/internal/config"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/users"
)

// Key is one title: ("movie", 603) or ("tv", 1399).
type Key struct {
	Media string
	ID    int
}

// KeyOf reads a title key ("movie:603"); ok false for anything else.
func KeyOf(key string) (Key, bool) {
	m, id, ok := titles.Split(key)
	return Key{m, id}, ok
}

// String is the title key.
func (k Key) String() string { return titles.Key(k.Media, k.ID) }

// State is one person's state for a set of titles.
type State struct {
	UserID    int32
	Library   map[Key]string // in the library -> its Jellyfin item id ("" when only Movie Night's own library has it)
	Watchlist map[Key]bool
	Watched   map[Key]int // film: plays on distinct days; show: distinct episodes seen
	Ratings   map[Key]int
	Favorites map[Key]bool
	Arr       map[Key]arr.Media
	jfPublic  string
	// maxAge is the kid profile's limit (nil: anyone else); ages the age
	// rating of each title on the page whose rating is known (nil: none).
	maxAge *int16
	ages   map[Key]*int
	// hidden is the page's titles that are in a list hidden from this
	// profile (empty for a profile that hides no list).
	hidden map[Key]bool
	// libraryOnly: CATALOG_DISCOVERY is off, so only library titles are
	// shown to anyone.
	libraryOnly bool
}

// Restricted reports whether some titles are kept from this profile: a
// kid's (its age limit), one with lists hidden from it, or anyone's when
// CATALOG_DISCOVERY is off (everything outside the library). Pages that
// build cards without Load (Up next) ask it before loading the state just
// to filter.
func (s *Service) Restricted(u store.User) bool {
	return u.IsKid || len(u.HiddenLists) > 0 || !s.cfg.CatalogDiscovery
}

// AgeReader reads the age ratings of titles not rated yet (titles.Service).
type AgeReader interface {
	ReadAges(ctx context.Context, keys []string, maxFetch int) (map[string]*int, error)
}

// KidAgeReads bounds how many unrated titles one kid's page reads from TMDB
// (the first visit of a kid to a page of new titles; each is then known).
const KidAgeReads = 40

// Service loads states.
type Service struct {
	q    *store.Queries
	cfg  *config.Config
	arr  *arr.Map
	ages AgeReader
	log  *slog.Logger
}

// New makes the service. ages reads ratings not known yet, for kid profiles.
func New(q *store.Queries, cfg *config.Config, status *arr.Map, ages AgeReader, log *slog.Logger) *Service {
	return &Service{q: q, cfg: cfg, arr: status, ages: ages, log: log}
}

// ArrFor is the Radarr/Sonarr status of keys, from the shared map, for a
// page that needs nothing else of the state (Up next's waiting cards).
func (s *Service) ArrFor(ctx context.Context, keys []Key) map[Key]arr.Media {
	raw := make([]string, len(keys))
	for i, k := range keys {
		raw[i] = k.String()
	}
	got := s.arr.Get(ctx, raw)
	out := make(map[Key]arr.Media, len(got))
	for _, k := range keys {
		if md, ok := got[k.String()]; ok {
			out[k] = md
		}
	}
	return out
}

// Load reads the person's state for keys (title keys; anything else is
// skipped). An empty set costs nothing. A film's watch count is the days
// it was watched on, in the person's zone (users.Location).
func (s *Service) Load(ctx context.Context, u store.User, keys []string) (*State, error) {
	userID := u.ID
	st := &State{UserID: userID, Library: map[Key]string{}, Watchlist: map[Key]bool{}, Watched: map[Key]int{},
		Ratings: map[Key]int{}, Favorites: map[Key]bool{}, Arr: map[Key]arr.Media{},
		jfPublic: strings.TrimRight(s.cfg.JellyfinPublicURL, "/"), maxAge: kidLimit(u), ages: map[Key]*int{},
		hidden: map[Key]bool{}, libraryOnly: !s.cfg.CatalogDiscovery}
	var medias []string
	var ids []int32
	var want []Key
	seen := make(map[Key]bool, len(keys))
	for _, raw := range keys {
		k, ok := KeyOf(raw)
		if !ok || seen[k] {
			continue
		}
		seen[k] = true
		want = append(want, k)
		medias = append(medias, k.Media)
		ids = append(ids, int32(k.ID))
	}
	if len(want) == 0 {
		return st, nil
	}
	rows, err := s.q.StateForTitles(ctx, store.StateForTitlesParams{Medias: medias, Ids: ids, UserID: userID,
		Tz: users.Location(u, s.cfg.Location).String(), Ages: st.maxAge != nil})
	if err != nil {
		return nil, fmt.Errorf("title state: %w", err)
	}
	for _, r := range rows {
		k := Key{r.MediaType, int(r.TmdbID)}
		switch r.Kind {
		case "w":
			st.Watchlist[k] = true
		case "r":
			st.Ratings[k] = int(r.N)
		case "f":
			st.Favorites[k] = true
		case "h":
			st.Watched[k] = int(r.N)
		case "l":
			st.Library[k] = r.Jf
		case "a":
			if r.N >= 0 {
				a := int(r.N)
				st.ages[k] = &a
			} else {
				st.ages[k] = nil
			}
		}
	}
	if len(u.HiddenLists) > 0 {
		hidden, err := s.q.HiddenAmong(ctx, store.HiddenAmongParams{Medias: medias, Ids: ids, Lists: u.HiddenLists})
		if err != nil {
			return nil, fmt.Errorf("hidden lists: %w", err)
		}
		for _, h := range hidden {
			st.hidden[Key{h.MediaType, int(h.TmdbID)}] = true
		}
	}
	if st.maxAge != nil {
		s.readAges(ctx, st, want)
	}
	st.Arr = s.ArrFor(ctx, want)
	return st, nil
}

// kidLimit is a kid profile's age limit, nil for anyone else. A kid row
// without a limit (the CHECK forbids it) would count as all ages.
func kidLimit(u store.User) *int16 {
	if !u.IsKid {
		return nil
	}
	if u.MaxAge == nil {
		var zero int16
		return &zero
	}
	return u.MaxAge
}

// readAges reads from TMDB the ratings of the page's titles not rated yet,
// for a kid's page. TMDB trouble is logged, not returned: those titles are
// simply left out of this page.
func (s *Service) readAges(ctx context.Context, st *State, want []Key) {
	var unknown []string
	for _, k := range want {
		if _, ok := st.ages[k]; !ok {
			unknown = append(unknown, k.String())
		}
	}
	if len(unknown) == 0 || s.ages == nil {
		return
	}
	got, err := s.ages.ReadAges(ctx, unknown, KidAgeReads)
	if err != nil {
		s.log.WarnContext(ctx, "reading age ratings failed; those titles are left out", "err", err)
		return
	}
	for raw, a := range got {
		if k, ok := KeyOf(raw); ok {
			st.ages[k] = a
		}
	}
}

// Allowed reports whether this person may see the title: not when it is
// outside the library while CATALOG_DISCOVERY is off, nor when it is in a
// list hidden from their profile; else always, but on a kid profile only a
// title whose known rating is within its limit.
func (st *State) Allowed(media string, id int) bool {
	k := Key{media, id}
	if media != "tv" {
		k.Media = "movie"
	}
	if _, inLib := st.Library[k]; st.libraryOnly && !inLib {
		return false
	}
	if st.hidden[k] {
		return false
	}
	if st.maxAge == nil {
		return true
	}
	a, known := st.ages[k]
	return known && agerating.Allowed(st.maxAge, a)
}

// Visible is keys (title keys) less those kept from this profile, in
// order: for the few places that show titles without making cards (a list's
// collage posters, /titles/fill, the rate prompt). A profile kept from
// nothing gets keys back without a query.
func (s *Service) Visible(ctx context.Context, u store.User, keys []string) ([]string, error) {
	if !s.Restricted(u) || len(keys) == 0 {
		return keys, nil
	}
	st, err := s.Load(ctx, u, keys)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(keys))
	for _, raw := range keys {
		if k, ok := KeyOf(raw); ok && st.Allowed(k.Media, k.ID) {
			out = append(out, raw)
		}
	}
	return out, nil
}

// InLibrary reports whether one title is in the library (Jellyfin's or
// Reelwise's own): the title guard's question while CATALOG_DISCOVERY is
// off. One state query, as for a page of one card.
func (s *Service) InLibrary(ctx context.Context, u store.User, media string, id int) (bool, error) {
	st, err := s.LoadKeys(ctx, u, []Key{{media, id}})
	if err != nil {
		return false, err
	}
	_, in := st.Library[Key{media, id}]
	return in, nil
}

// LoadKeys is Load for Keys.
func (s *Service) LoadKeys(ctx context.Context, u store.User, keys []Key) (*State, error) {
	raw := make([]string, len(keys))
	for i, k := range keys {
		raw[i] = k.String()
	}
	return s.Load(ctx, u, raw)
}

// JellyfinURL is the Jellyfin web page of an item.
func JellyfinURL(public, itemID string) *string {
	if itemID == "" || public == "" {
		return nil
	}
	u := strings.TrimRight(public, "/") + "/web/#/details?id=" + itemID
	return &u
}

// statusWord is a status as TitleState.request names it; nil for "".
func statusWord(status string) *string {
	if status == "" {
		return nil
	}
	return &status
}

// RequestWord is what the request button shows: the status, but nothing
// once the title is in the library and nothing of it is downloading (a
// film Radarr has, a show with every season here).
func RequestWord(inLibrary bool, status *string) *string {
	if inLibrary && (status == nil || *status == arr.Available) {
		return nil
	}
	return status
}

// Of is one title's state.
func (st *State) Of(media string, id int) schema.TitleState {
	k := Key{media, id}
	if media != "tv" {
		k.Media = "movie"
	}
	md := st.Arr[k]
	jf, inLib := st.Library[k]
	status := statusWord(md.Status)
	out := schema.TitleState{
		InLibrary: inLib, JellyfinURL: JellyfinURL(st.jfPublic, jf), Progress: md.Progress,
		Watchlist: st.Watchlist[k], Watched: st.Watched[k], Favorite: st.Favorites[k],
	}
	if jf != "" {
		out.JellyfinID = &jf
	}
	out.Request = RequestWord(inLib, status)
	if r, ok := st.Ratings[k]; ok {
		out.Rating = &r
	}
	return out
}

// Card is a title's card for this person.
func (st *State) Card(m *titles.Meta) schema.Card {
	c := schema.Card{TitleState: st.Of(m.MediaType, m.TMDBID), Key: m.Key, MediaType: schema.MediaType(m.MediaType),
		TMDBID: m.TMDBID, Title: m.Title, Year: m.Year, Poster: m.PosterPath, Backdrop: m.BackdropPath, Vote: m.Vote()}
	return c
}

// Cards makes cards for metas in order, skipping nils, repeats and, on a
// kid profile, titles beyond its limit.
func (st *State) Cards(metas []*titles.Meta) []schema.Card {
	out := make([]schema.Card, 0, len(metas))
	seen := make(map[string]bool, len(metas))
	for _, m := range metas {
		if m == nil || seen[m.Key] || !st.Allowed(m.MediaType, m.TMDBID) {
			continue
		}
		seen[m.Key] = true
		out = append(out, st.Card(m))
	}
	return out
}
