package libraries

import (
	"testing"

	"movienight/server/internal/media/naming"
	"movienight/server/internal/store"
)

// A file on record is read again when its name says something else now, and
// only then: otherwise every scan would probe the whole library.
func TestNamedOtherwise(t *testing.T) {
	n := func(v int32) *int32 { return &v }
	const path = "Show.Name.S01.1080p-GRP/Show.Name.S01E05-720p.mkv"
	now := naming.Parse(path, naming.Shows)
	if !namedOtherwise(store.MediaKnownRow{ParsedTitle: "Show Name S01", Season: n(1), Episode: n(5), EpisodeEnd: n(720)}, now, naming.Shows) {
		t.Error("a season's folder read as the show's name was kept")
	}
	if namedOtherwise(store.MediaKnownRow{ParsedTitle: "Show Name", Season: n(1), Episode: n(5)}, now, naming.Shows) {
		t.Error("an unchanged name is read again")
	}
	none := naming.Parse("Show/Behind it all.mkv", naming.Shows)
	if namedOtherwise(store.MediaKnownRow{ParsedTitle: "Show"}, none, naming.Shows) {
		t.Error("a file with no episode is read again at every scan")
	}
	film := naming.Parse("Heat (1995)/Heat.mkv", naming.Movies)
	if namedOtherwise(store.MediaKnownRow{ParsedTitle: "Heat", ParsedYear: n(1995)}, film, naming.Movies) {
		t.Error("an unchanged film is read again")
	}
}
