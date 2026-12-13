package profiles

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"movienight/server/internal/agerating"
	"movienight/server/internal/apierr"
	"movienight/server/internal/auth"
	"movienight/server/internal/store"
)

// Guard keeps kid profiles to what is theirs, and every profile away from
// the lists hidden from it, in front of every API operation (a Huma
// middleware), so no route has to remember it:
//
//   - the settings, profile management, devices and admin routes answer
//     403 on a kid's profile (kidForbidden);
//   - every route about one title (/api/v1/title/{media}/{tmdb_id}/...:
//     its page, seasons, marks, request, Play, Play here, subtitles)
//     answers 404 for a title outside the library while CATALOG_DISCOVERY
//     is off (library, non-nil), and 403 when the title is in a list hidden from the profile
//     (users.hidden_lists, migration 0039), or, on a kid's profile, is
//     above its age limit or has no known rating. Play and Play here are
//     such routes, and the stream proxy only serves what they handed out,
//     so a blocked title cannot be played by typing its address either.
//
// Cards (Home, search, lists, ...) are filtered where they are built
// (package userstate). Anyone else's request passes straight through: an
// operation the guard has no rule for is not even looked at, and the
// sign-in it resolves for one that has is the one the handler then reuses.
type Guard struct {
	auth    *auth.Authenticator
	ages    AgeSource
	lists   ListSource
	library LibrarySource
}

// LibrarySource says whether a title is in the library (userstate.Service).
type LibrarySource interface {
	InLibrary(ctx context.Context, u store.User, media string, id int) (bool, error)
}

// AgeSource is a title's age rating (titles.Service.Age).
type AgeSource interface {
	Age(ctx context.Context, media string, id int) (age *int, ok bool, err error)
}

// ListSource says whether a title is in any of some lists (store.Queries).
type ListSource interface {
	TitleInLists(ctx context.Context, arg store.TitleInListsParams) (bool, error)
}

// NewGuard makes the guard. library is nil unless CATALOG_DISCOVERY is
// off: then every title page outside the library is refused.
func NewGuard(a *auth.Authenticator, ages AgeSource, lists ListSource, library LibrarySource) *Guard {
	return &Guard{auth: a, ages: ages, lists: lists, library: library}
}

// MsgNotInLibrary is what a title outside the library reads while
// CATALOG_DISCOVERY is off.
const MsgNotInLibrary = "Not in this server's library"

// titlePrefix is the path every route about one title starts with.
const titlePrefix = "/api/v1/title/{media}/{tmdb_id}"

// MsgNotForProfile is what a kid's profile reads for a title above its
// limit.
const MsgNotForProfile = "Not available on this profile"

// Middleware is the Huma middleware.
func (g *Guard) Middleware(ctx huma.Context, next func(huma.Context)) {
	op := ctx.Operation()
	if op == nil {
		next(ctx)
		return
	}
	path, method := op.Path, op.Method
	title := strings.HasPrefix(path, titlePrefix)
	if !title && !kidForbidden(method, path) {
		next(ctx)
		return
	}
	id, err := g.auth.Optional(ctx.Context())
	if err != nil || id == nil || !(id.User.IsKid || len(id.User.HiddenLists) > 0 || (title && g.library != nil)) {
		// A profile kept from nothing (nearly all of them) costs no more
		// than the sign-in the handler reuses; the handler answers
		// sign-in trouble as it always does.
		next(ctx)
		return
	}
	if !title {
		if !id.User.IsKid {
			next(ctx) // hidden lists keep titles away, not routes
			return
		}
		g.refuse(ctx, apierr.New(http.StatusForbidden, msgKidNoManage))
		return
	}
	tmdbID, err := strconv.Atoi(ctx.Param("tmdb_id"))
	media := ctx.Param("media")
	if err != nil || (media != "movie" && media != "tv") {
		next(ctx) // not a title: the handler's validation answers
		return
	}
	if g.library != nil {
		in, err := g.library.InLibrary(ctx.Context(), id.User, media, tmdbID)
		if err != nil {
			g.refuse(ctx, apierr.Internal())
			return
		}
		if !in {
			g.refuse(ctx, apierr.New(http.StatusNotFound, MsgNotInLibrary))
			return
		}
	}
	allowed, err := g.Allowed(ctx.Context(), id.User, media, tmdbID)
	if err != nil {
		g.refuse(ctx, apierr.Internal())
		return
	}
	if !allowed {
		g.refuse(ctx, apierr.New(http.StatusForbidden, MsgNotForProfile))
		return
	}
	next(ctx)
}

// Allowed reports whether a profile may open a title: never one in a list
// hidden from the profile; else always for anyone but a kid, and for a kid
// only a title rated within its limit. A rating that cannot be read just
// now (TMDB down) is not allowed.
func (g *Guard) Allowed(ctx context.Context, u store.User, media string, tmdbID int) (bool, error) {
	if len(u.HiddenLists) > 0 {
		in, err := g.lists.TitleInLists(ctx, store.TitleInListsParams{Lists: u.HiddenLists, MediaType: media, TmdbID: int32(tmdbID)})
		if err != nil || in {
			return false, err
		}
	}
	if !u.IsKid {
		return true, nil
	}
	age, ok, err := g.ages.Age(ctx, media, tmdbID)
	if err != nil || !ok {
		return false, err
	}
	limit := u.MaxAge
	if limit == nil {
		var zero int16
		limit = &zero
	}
	return agerating.Allowed(limit, age), nil
}

func (g *Guard) refuse(ctx huma.Context, e *apierr.Error) {
	_, w := humago.Unwrap(ctx)
	apierr.Write(w, e)
}

// kidForbidden is the routes a kid's profile may not use: settings (but a
// device reporting its time zone, which is not a choice), profile
// management (but picking a profile), kids' requests waiting for a parent,
// devices, digests, the libraries, the manual syncs and the data export.
func kidForbidden(method, path string) bool {
	switch {
	case path == "/api/v1/me/time-zone":
		return false // the browser's or phone's own report
	case path == "/api/v1/me/push", path == "/api/v1/me/push/settings":
		return false // the phone's own notifications (a kid's request that arrived), and which it wants
	case path == "/api/v1/profiles/{profile_id}/select" || path == "/api/v1/profiles" && method == http.MethodGet:
		return false // the picker
	case strings.HasPrefix(path, "/api/v1/profiles"),
		strings.HasPrefix(path, "/api/v1/approvals"),
		strings.HasPrefix(path, "/api/v1/me/devices"),
		strings.HasPrefix(path, "/api/v1/me/digests"),
		strings.HasPrefix(path, "/api/v1/libraries"),
		strings.HasPrefix(path, "/api/v1/sync/"),
		path == "/api/v1/export":
		return true
	case method == http.MethodGet:
		return false // reading one's own settings (the player reads them)
	case strings.HasPrefix(path, "/api/v1/me/"),
		strings.HasPrefix(path, "/api/v1/home/config"):
		return true
	}
	return false
}
