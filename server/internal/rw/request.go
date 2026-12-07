package rw

import (
	"context"
	"net/http"

	"movienight/server/internal/arrqueue"
	"movienight/server/internal/asked"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
)

// Requested is what a request did.
type Requested struct {
	// Already: Radarr has the film, or wants it, as far as the shared map
	// knows; nothing new is kept.
	Already bool
	// DryRun: DRY_RUN is on; the request was kept and nothing was sent.
	DryRun bool
	// Queued: kept, to be handed to Radarr or Sonarr in the background
	// (internal/arrqueue); the title reads "Requested" from now on.
	Queued bool
}

// Request keeps a request for Radarr (a film) or Sonarr (a show: the whole
// show, some seasons or some single episodes, as ask says) and who asked,
// and has it handed over in the background: it never waits on Radarr or
// Sonarr (a busy one took 19 s a call, and the TV app gave up first). The
// title page's Request, and a grown-up approving a kid's (askerID is then
// the kid's profile and approverID the grown-up's, so "who asked" stays
// the kid).
//
// Anyone signed in may request, with or without a Jellyfin link: a
// household's members are the install's people, and Radarr and Sonarr have
// no users of their own to answer to. A kid's profile is the one
// exception, handled before this (profiles.Ask).
//
// A film the shared map says Radarr has or wants already is not kept
// again (Already): the person asked for nothing new. Anything else is kept
// (pressing again merges into the one kept), and the hand-over decides the
// rest: a show's seasons and episodes Sonarr wanted already are nobody's
// new request, and a request they had all of is dropped. Under DRY_RUN
// nothing is sent and the request is kept as dry_run, as asked.
func (d *Deps) Request(ctx context.Context, askerID int32, approverID *int32, media string, id int, ask asked.Ask) (Requested, error) {
	var out Requested
	if !d.Cfg.DryRun && !d.Arr.Ready(media) {
		what := "Films"
		if media == "tv" {
			what = "Shows"
		}
		return out, Err(http.StatusServiceUnavailable, what+" can't be requested on this install")
	}
	if d.Cfg.DryRun {
		out.DryRun = true
		ss := make([]int32, len(ask.Seasons))
		for i, n := range ask.Seasons {
			ss[i] = int32(n)
		}
		if err := d.Q.RecordRequest(ctx, store.RecordRequestParams{UserID: askerID, ApprovedBy: approverID,
			MediaType: media, TmdbID: int32(id), Seasons: ss, Episodes: asked.Encode(ask.Episodes), Status: "dry_run"}); err != nil {
			return out, err
		}
	} else {
		// The map's word for a film (Radarr has its file, or wants it) is
		// enough to say "already" now; asking Radarr would be the wait this
		// avoids. A show's seasons are Sonarr's to sort out on hand-over.
		key := titles.Key(media, id)
		if md, ok := d.Arr.Map.Get(ctx, []string{key})[key]; media == "movie" && ok && md.Status != "" {
			out.Already = true
		} else {
			if err := d.Requests.Add(ctx, arrqueue.Ask{UserID: askerID, ApprovedBy: approverID, Media: media, TMDBID: id, Ask: ask}); err != nil {
				return out, err
			}
			out.Queued = true
			d.Requests.Kick(ctx)
		}
	}
	// Who asked, by numeric id, never what (docs/limits.md, "Logs").
	d.Log.InfoContext(ctx, "request made", "user_id", askerID, "already", out.Already, "dry_run", out.DryRun, "queued", out.Queued)
	return out, nil
}
