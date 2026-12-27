package playback

// Copies kept on a phone (the Android phone and iPhone apps' "Save
// offline"), to watch without a connection. Only a film or episode in
// Reelwise's own libraries: the bytes come from the media service, as the
// file itself when the phone plays it, else converted, in parts that make
// one MP4 file put together (protocol.SaveParts).
//
// Saving is no play: it opens no play session, so a film somebody is
// watching meanwhile goes on. What was watched offline is told afterwards
// (SavedPlay), dated when it happened.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/apierr"
	"movienight/server/internal/cache"
	"movienight/server/internal/crypto"
	"movienight/server/internal/jfplay"
	"movienight/server/internal/libraries"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/scrobble"
	"movienight/server/internal/store"
	"movienight/server/internal/stream"
	"movienight/server/internal/ticket"
)

// SaveRequest asks for a copy to keep.
type SaveRequest struct {
	Season, Episode *int
	Caps            BrowserCaps
	Quality         string // a Quality preset's id; "" keeps the file's own
	Replace         string // the ticket this save goes on from (it ran out)
}

// Save is everything the phone needs to fetch the copy and to play it
// without the server.
type Save struct {
	Watch
	Size  int64  // bytes: the file's own, or about what a converted copy takes
	Parts int    // 0: URL is the file itself; else how many parts there are
	Part  string // a part's address, "{n}" for its number (0 first)
}

var errNotSaved = apierr.New(http.StatusUnprocessableEntity, "Only films and episodes in Reelwise's own libraries can be saved")

// Save starts, or goes on with, a copy.
func (s *Service) Save(ctx context.Context, u store.User, media string, tmdbID int, r SaveRequest) (Save, error) {
	f, err := s.libraryFile(ctx, u, media, tmdbID, r.Season, r.Episode)
	if err != nil {
		return Save{}, err
	}
	if f == nil {
		return Save{}, errNotSaved
	}
	play := protocol.SavePlay + crypto.NewToken(16)
	if r.Replace != "" {
		c, err := s.tickets.Owned(r.Replace, u.ID)
		if err != nil || c.Item != itemOf(f) {
			// Another file has taken its place: parts of two never mix.
			return Save{}, apierr.New(http.StatusGone, "This film's file has changed. Save it again.")
		}
		play = c.Play
	}
	q, err := preset(r.Quality)
	if err != nil {
		return Save{}, err
	}
	pl, err := plan.Decide(f.Probe, r.Caps.plan(), nil, q)
	if err != nil {
		return Save{}, errNotPlayable
	}
	pictures := pl.Mode == plan.Direct && r.Caps.PictureSubs
	start, err := s.startSubtitle(ctx, u, media, tmdbID, f.Season, f.Episode, itemOf(f), libraryCandidates(f.Probe, pictures),
		probeLanguage(f.Probe, nil))
	if err != nil {
		return Save{}, err
	}
	w, credits, err := s.describe(ctx, media, tmdbID, f, pl)
	if err != nil {
		return Save{}, err
	}
	if w.Resume, err = s.resumeAt(ctx, u, media, tmdbID, w, 0); err != nil {
		return Save{}, err
	}
	w.Play = play
	w.Ticket = s.tickets.Sign(ticket.Claims{Member: u.ID, Item: itemOf(f), Source: itemOf(f), Play: play, File: f.Path,
		Plan: pl.String(), Runtime: int(f.Probe.Duration), Credits: credits, First: f.First, Last: f.Last})
	prefix := stream.LibraryPrefix(s.cfg.Media.PublicURL)
	out := Save{Size: f.Size}
	if pl.Mode == plan.Direct {
		w.Mode, w.URL = "direct", stream.FileURL(prefix, w.Ticket, f.Probe.Container)
	} else {
		w.Mode = "hls"
		out.Parts, out.Part = protocol.SaveParts(f.Probe.Duration), stream.SaveURL(prefix, w.Ticket)
		if q, _ := preset(pl.Quality); q.Capped() {
			out.Size = min(out.Size, int64(float64(q.Bitrate())*f.Probe.Duration/8))
		}
	}
	w.Audio, w.Subs = libraryTracks(f.Probe, prefix, w.Ticket, pictures)
	if pl.Audio >= 0 {
		a := pl.Audio
		w.AudioIdx = &a
	}
	if err := s.finishSubtitles(ctx, u, &w, start, itemOf(f)); err != nil {
		return Save{}, err
	}
	for _, a := range f.Probe.Of("attachment") {
		if isFontFile(a.MimeType, a.FileName) {
			w.Fonts = append(w.Fonts, stream.AttachmentURL(prefix, w.Ticket, a.Index))
		}
	}
	out.Watch = w
	return out, nil
}

// SavedPlay is where a saved copy was stopped, told when the phone is
// connected again.
type SavedPlay struct {
	Season, Episode *int
	Position        float64
	Duration        float64
	Credits         float64   // where the end credits start; 0 not known
	At              time.Time // when it was stopped, by the phone's clock
	ID              string    // one per viewing: the same one told twice counts once
}

// SavedPlayed keeps it: a watch in the history when it got to the end
// (WatchedAtEnd), else the place, unless a newer one is known. It answers
// whether it counted as watched.
func (s *Service) SavedPlayed(ctx context.Context, u store.User, media string, tmdbID int, p SavedPlay) (bool, error) {
	if media == "tv" && (p.Season == nil || p.Episode == nil) {
		return false, apierr.New(http.StatusUnprocessableEntity, "Which episode?")
	}
	if media == "movie" {
		p.Season, p.Episode = nil, nil
	}
	if now := s.now(); p.At.IsZero() || p.At.After(now) {
		p.At = now // a phone's clock can run ahead
	}
	at := p.At.UTC()
	kind := "movie"
	if media != "movie" {
		kind = "episode"
	}
	id := int32(tmdbID)
	title := fmt.Sprintf("%s %d", media, tmdbID)
	if meta, err := s.titles.One(ctx, media, tmdbID); err != nil {
		return false, err
	} else if meta != nil && meta.Title != "" {
		title = meta.Title
	}
	key := scrobble.ProgressKey(kind, id, i32(p.Season), i32(p.Episode))
	defer s.cache.Forget(ctx, cache.ContinueKey(u.ID))
	twin := s.jellyfinTwin(ctx, u, media, tmdbID, Watch{Season: p.Season, Episode: p.Episode})

	if !WatchedAtEnd(p.Position, p.Duration, p.Credits) {
		if p.Position <= 0 {
			return false, nil
		}
		var name *string
		if p.Episode != nil {
			n := s.episodeName(ctx, tmdbID, *p.Season, *p.Episode)
			name = &n
		}
		var dur *int32
		if p.Duration > 0 {
			d := int32(p.Duration)
			dur = &d
		}
		if err := s.q.ProgressSaveOffline(ctx, store.ProgressSaveOfflineParams{UserID: u.ID, Key: key, MediaType: kind, TmdbID: id,
			Season: i32(p.Season), Episode: i32(p.Episode), Title: title, EpisodeTitle: name, PositionS: int32(p.Position),
			DurationS: dur, Client: "Reelwise", Device: "Saved copy", At: at}); err != nil {
			return false, err
		}
		// Jellyfin's place follows only when this one was kept (a newer one stays).
		if now, err := s.q.ProgressAt(ctx, store.ProgressAtParams{UserID: u.ID, Key: key}); err == nil && now.PositionS == int32(p.Position) &&
			twin != "" && u.JellyfinUserID != nil && s.jf != nil {
			if err := s.jf.SavePosition(ctx, *u.JellyfinUserID, twin, jfplay.Ticks(p.Position)); err != nil {
				s.log.WarnContext(ctx, "saving the Jellyfin resume point of a saved copy failed", "user", u.ID, "err", err)
			}
		}
		return false, nil
	}

	// A file of several episodes was watched to its end: all of them.
	episodes := []*int{p.Episode}
	if f, err := s.fileOf(ctx, u, media, tmdbID, p); err != nil {
		return false, err
	} else if f != nil && f.Last > 0 {
		episodes = nil
		for n := f.First; n <= f.Last; n++ {
			episodes = append(episodes, &n)
		}
	}
	for _, ep := range episodes {
		ref := protocol.SavePlay + p.ID
		if ep != nil {
			ref += fmt.Sprintf("-%d", *ep)
		}
		_, err := s.q.ScrobbleAdd(ctx, store.ScrobbleAddParams{UserID: u.ID, MediaType: kind, TmdbID: &id, Season: i32(p.Season),
			Episode: i32(ep), Title: title, WatchedAt: at, Source: "player", SourceRef: &ref})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) { // no row: told before
			return false, err
		}
	}
	if media == "movie" {
		if err := s.q.WatchlistDropMovie(ctx, store.WatchlistDropMovieParams{UserID: u.ID, TmdbID: id}); err != nil {
			return false, err
		}
	}
	if err := s.q.ProgressClearBefore(ctx, store.ProgressClearBeforeParams{UserID: u.ID, Key: key, At: at}); err != nil {
		return false, err
	}
	if twin != "" && u.JellyfinUserID != nil {
		if err := s.clients.Jellyfin.MarkPlayed(ctx, *u.JellyfinUserID, twin, at); err != nil {
			s.log.WarnContext(ctx, "marking a saved copy played in Jellyfin failed", "user", u.ID, "err", err)
		}
	}
	return true, nil
}

func (s *Service) fileOf(ctx context.Context, u store.User, media string, tmdbID int, p SavedPlay) (*libraries.File, error) {
	if media == "movie" {
		return nil, nil
	}
	return s.libraryFile(ctx, u, media, tmdbID, p.Season, p.Episode)
}

// Place is where the person got to in a title on any device, and when: the
// phone starts a saved copy from it when it is newer than its own. Watched
// to the end, it is the beginning, as of then.
func (s *Service) Place(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int) (float64, *time.Time, error) {
	kind := "movie"
	if media != "movie" {
		kind = "episode"
	}
	id := int32(tmdbID)
	r, err := s.q.ProgressAt(ctx, store.ProgressAtParams{UserID: u.ID, Key: scrobble.ProgressKey(kind, int32(tmdbID), i32(season), i32(episode))})
	if errors.Is(err, pgx.ErrNoRows) {
		w, err := s.q.WatchedLast(ctx, store.WatchedLastParams{UserID: u.ID, MediaType: kind, TmdbID: &id, Season: i32(season), Episode: i32(episode)})
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil, nil
		}
		w = w.UTC()
		return 0, &w, err
	}
	if err != nil {
		return 0, nil, err
	}
	at := r.UpdatedAt.UTC()
	return float64(r.PositionS), &at, nil
}
