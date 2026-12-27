package devices

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"movienight/server/internal/playback"
	"movienight/server/internal/rw"
	"movienight/server/internal/rw/schema"
)

func caps(c schema.WatchCaps) playback.BrowserCaps {
	return playback.BrowserCaps{DirectContainers: c.DirectContainers, DirectVideo: c.DirectVideo, DirectAudio: c.DirectAudio,
		HLSVideo: c.HLSVideo, HLSAudio: c.HLSAudio, AudioChannels: c.AudioChannels, PictureSubs: c.PictureSubs}
}

// registerSave adds the phone apps' "Save offline": a copy to keep, and
// what was watched of it without a connection.
func registerSave(d *rw.Deps) {
	huma.Register(d.Huma(), huma.Operation{
		OperationID: "save_api_v1_title__media___tmdb_id__save_post", Method: http.MethodPost,
		Path: "/api/v1/title/{media}/{tmdb_id}/save", Summary: "Save", Tags: []string{"play"},
		Description: "A copy to keep on a phone: the file itself, or a converted one in parts that make one MP4 put together.",
	}, func(ctx context.Context, in *struct {
		PlayTitlePath
		Body schema.SaveIn
	}) (*rw.Body[schema.SaveOut], error) {
		id, err := d.User(ctx)
		if err != nil {
			return nil, err
		}
		b := in.Body
		s, err := d.Playback.Save(ctx, id.User, in.Media, in.TMDBID, playback.SaveRequest{Season: b.Season, Episode: b.Episode,
			Caps: caps(b.Caps), Quality: deref(b.Quality), Replace: deref(b.Replace)})
		if err != nil {
			return nil, d.Fail(ctx, err)
		}
		return rw.Out(schema.SaveOut{Watch: watchOut(s.Watch), Size: s.Size, Parts: s.Parts, PartURL: s.Part}), nil
	})

	huma.Register(d.Huma(), huma.Operation{
		OperationID: "saved_play_api_v1_title__media___tmdb_id__saved_play_post", Method: http.MethodPost,
		Path: "/api/v1/title/{media}/{tmdb_id}/saved-play", Summary: "Saved Play", Tags: []string{"play"},
		Description: "Where a saved copy was stopped, told when the phone is connected again. At the end it records the watch, once per id.",
	}, func(ctx context.Context, in *struct {
		PlayTitlePath
		Body schema.SavedPlayIn
	}) (*rw.Body[schema.WatchReportOut], error) {
		id, err := d.User(ctx)
		if err != nil {
			return nil, err
		}
		b := in.Body
		watched, err := d.Playback.SavedPlayed(ctx, id.User, in.Media, in.TMDBID, playback.SavedPlay{Season: b.Season, Episode: b.Episode,
			Position: b.PositionS, Duration: b.DurationS, Credits: b.CreditsS, At: b.At, ID: b.ID})
		if err != nil {
			return nil, d.Fail(ctx, err)
		}
		return rw.Out(schema.WatchReportOut{Ok: true, Watched: watched}), nil
	})

	huma.Register(d.Huma(), huma.Operation{
		OperationID: "saved_place_api_v1_title__media___tmdb_id__saved_play_get", Method: http.MethodGet,
		Path: "/api/v1/title/{media}/{tmdb_id}/saved-play", Summary: "Saved Place", Tags: []string{"play"},
		Description: "Where the person got to on any device, and when.",
	}, func(ctx context.Context, in *struct {
		PlayTitlePath
		Season  optionalInt `query:"season" minimum:"0" maximum:"2147483647"`
		Episode optionalInt `query:"episode" minimum:"0" maximum:"2147483647"`
	}) (*rw.Body[schema.PlaceOut], error) {
		id, err := d.User(ctx)
		if err != nil {
			return nil, err
		}
		pos, at, err := d.Playback.Place(ctx, id.User, in.Media, in.TMDBID, in.Season.ptr(), in.Episode.ptr())
		if err != nil {
			return nil, d.Fail(ctx, err)
		}
		return rw.Out(schema.PlaceOut{PositionS: pos, At: at}), nil
	})
}
