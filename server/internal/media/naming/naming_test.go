package naming

import "testing"

func TestFilms(t *testing.T) {
	cases := []struct {
		path  string
		title string
		year  int
		tmdb  int
		imdb  string
		skip  bool
	}{
		// Radarr and Jellyfin layouts.
		{"Inception (2010)/Inception (2010).mkv", "Inception", 2010, 0, "", false},
		{"Inception (2010) [tmdbid-27205]/Inception (2010) - Bluray-1080p.mkv", "Inception", 2010, 27205, "", false},
		{"Fight Club (1999) {tmdb-550}/Fight Club (1999).mp4", "Fight Club", 1999, 550, "", false},
		{"Fight Club (1999) [imdbid-tt0137523]/Fight Club.mkv", "Fight Club", 1999, 0, "tt0137523", false},
		{"The Matrix (1999) {imdb-tt0133093}/movie.mkv", "The Matrix", 1999, 0, "tt0133093", false},
		{"Arrival (2016) [tmdb=329865]/Arrival.mkv", "Arrival", 2016, 329865, "", false},
		// The file's own id wins over its folder's.
		{"Some Film (2001) [tmdbid-1]/Some Film (2001) [tmdbid-2].mkv", "Some Film", 2001, 2, "", false},
		// Scene names.
		{"Inception.2010.1080p.BluRay.x264-SPARKS.mkv", "Inception", 2010, 0, "", false},
		{"The.Dark.Knight.2008.2160p.UHD.BluRay.REMUX.HDR.HEVC.Atmos-EPSiLON.mkv", "The Dark Knight", 2008, 0, "", false},
		{"Mad.Max.Fury.Road.2015.WEB-DL.DDP5.1.H.264-NTb.mkv", "Mad Max Fury Road", 2015, 0, "", false},
		{"Spirited_Away_2001_720p.mp4", "Spirited Away", 2001, 0, "", false},
		{"Movies/Amelie.2001.tt0211915.mkv", "Amelie", 2001, 0, "tt0211915", false},
		// Years in titles.
		{"Blade Runner 2049 (2017)/Blade Runner 2049 (2017).mkv", "Blade Runner 2049", 2017, 0, "", false},
		{"1917 (2019)/1917.mkv", "1917", 2019, 0, "", false},
		{"2001 A Space Odyssey (1968).mkv", "2001 A Space Odyssey", 1968, 0, "", false},
		{"2012.mkv", "2012", 0, 0, "", false},
		{"Blade.Runner.2049.2017.1080p.mkv", "Blade Runner 2049", 2017, 0, "", false},
		// A flat folder with no year, and a title with punctuation.
		{"Amélie.mkv", "Amélie", 0, 0, "", false},
		{"Mission - Impossible (1996).mkv", "Mission - Impossible", 1996, 0, "", false},
		{"Mr. Nobody (2009).mkv", "Mr. Nobody", 2009, 0, "", false},
		// A folder that names the film, with a file that does not.
		{"Heat (1995)/1080p.mkv", "Heat", 1995, 0, "", false},
		// Extras are skipped.
		{"Heat (1995)/Heat-trailer.mkv", "Heat", 1995, 0, "", true},
		{"Heat (1995)/Extras/Making of.mkv", "Heat", 1995, 0, "", true},
		{"Heat (1995)/Featurettes/Interview.mkv", "Heat", 1995, 0, "", true},
		{"Heat.1995.1080p/sample.mkv", "Heat", 1995, 0, "", true},
		{"Heat (1995)/Heat (1995)-sample.mkv", "Heat", 1995, 0, "", true},
		// Words that are also tags or extras, in a film's own title.
		{"The.Others.mkv", "The Others", 0, 0, "", false},
		{"The.Big.Short.mkv", "The Big Short", 0, 0, "", false},
		{"Shorts/Luxo Jr. (1986)/Luxo Jr. (1986).mkv", "Luxo Jr", 1986, 0, "", false},
		{"A.Complete.Unknown.2024.1080p.WEB.H264-GRP.mkv", "A Complete Unknown", 2024, 0, "", false},
		{"Cam.2018.1080p.mkv", "Cam", 2018, 0, "", false},
		{"Limited.mkv", "Limited", 0, 0, "", false},
		{"Alien.1979.Extended.Cut.1080p.mkv", "Alien", 1979, 0, "", false},
		{"Alien Extended Cut 1080p.mkv", "Alien", 0, 0, "", false},
		// Folders of several films, parts, discs, and who shared it.
		{"The Matrix Trilogy (1999)/The Matrix Reloaded (2003).mkv", "The Matrix Reloaded", 2003, 0, "", false},
		{"Movies 2010/Inception.mkv", "Inception", 0, 0, "", false},
		{"Heat (1995)/CD1/heat-cd1.avi", "Heat", 1995, 0, "", false},
		{"Heat (1995)/BDMV/STREAM/00001.m2ts", "Heat", 1995, 0, "", false},
		{"Heat (1995)/VIDEO_TS/VTS_01_1.VOB", "", 0, 0, "", false},
		{"www.site.com - Heat (1995).mkv", "Heat", 1995, 0, "", false},
		// Brackets that are not ids are dropped.
		{"[Group] Your Name (2016) [1080p].mkv", "Your Name", 2016, 0, "", false},
	}
	for _, c := range cases {
		p := Parse(c.path, Movies)
		if c.skip {
			if !p.Skip {
				t.Errorf("%s: not skipped", c.path)
			}
			continue
		}
		if p.Title != c.title || p.Year != c.year || p.TMDB != c.tmdb || p.IMDb != c.imdb || p.Skip != c.skip {
			t.Errorf("%s: got %q %d tmdb %d imdb %q skip %v; want %q %d tmdb %d imdb %q skip %v",
				c.path, p.Title, p.Year, p.TMDB, p.IMDb, p.Skip, c.title, c.year, c.tmdb, c.imdb, c.skip)
		}
	}
}

func TestEpisodes(t *testing.T) {
	cases := []struct {
		path                 string
		title                string
		year, tmdb, tvdb     int
		season, episode, end int
	}{
		// Sonarr's layout.
		{"Breaking Bad (2008) [tvdbid-81189]/Season 01/Breaking Bad - S01E01 - Pilot.mkv", "Breaking Bad", 2008, 0, 81189, 1, 1, 0},
		{"Breaking Bad (2008) {tmdb-1396}/Season 5/Breaking Bad - S05E16 - Felina.mkv", "Breaking Bad", 2008, 1396, 0, 5, 16, 0},
		{"The Office (US)/Season 02/The Office (US) - S02E01E02 - The Dundies.mkv", "The Office (US)", 0, 0, 0, 2, 1, 2},
		{"Lost/Season 1/Lost - S01E01-E02.mkv", "Lost", 0, 0, 0, 1, 1, 2},
		{"Lost/Season 1/Lost.S01E03-04.mkv", "Lost", 0, 0, 0, 1, 3, 4},
		// Scene names, with and without a show folder.
		{"Game.of.Thrones.S08E06.1080p.WEB.H264-MEMENTO.mkv", "Game of Thrones", 0, 0, 0, 8, 6, 0},
		{"Severance.2022.S02E10.2160p.ATVP.WEB-DL.mkv", "Severance", 2022, 0, 0, 2, 10, 0},
		{"Severance/Severance.S02E10.2160p.ATVP.WEB-DL-GRP/Severance.S02E10.mkv", "Severance", 0, 0, 0, 2, 10, 0},
		{"Doctor Who (2005)/Season 1/Doctor.Who.2005.1x01.Rose.avi", "Doctor Who", 2005, 0, 0, 1, 1, 0},
		{"Show/s1e2.mp4", "Show", 0, 0, 0, 1, 2, 0},
		{"Show/S01.E03.mkv", "Show", 0, 0, 0, 1, 3, 0},
		// The season from the folder when the name has only the episode.
		{"Planet Earth/Season 2/Episode 3.mkv", "Planet Earth", 0, 0, 0, 2, 3, 0},
		{"Planet Earth/Specials/Planet Earth - S00E01 - Making Of.mkv", "Planet Earth", 0, 0, 0, 0, 1, 0},
		// A library pointed at one show: the season folder is the first one.
		{"Season 03/Show Name - S03E04.mkv", "Show Name", 0, 0, 0, 3, 4, 0},
		// Downloaded seasons: the season is in the show's folder.
		{"Show.Name.S01.1080p.BluRay.x264-GRP/Show.Name.S01E01.1080p.BluRay.x264-GRP.mkv", "Show Name", 0, 0, 0, 1, 1, 0},
		{"Show.Name.S01-S05.COMPLETE.1080p/Season 2/Show.Name.S02E01.mkv", "Show Name", 0, 0, 0, 2, 1, 0},
		{"Show.Name.S01.1080p-GRP/Show.Name.S01E01.mkv", "Show Name", 0, 0, 0, 1, 1, 0},
		{"Show Name (2019) S01 (1080p)/Show Name - S01E01 (1080p).mkv", "Show Name", 2019, 0, 0, 1, 1, 0},
		{"Show Name Season 2/Episode 3.mkv", "Show Name", 0, 0, 0, 2, 3, 0},
		{"Show Name/S01.1080p.WEB/Show.Name.S01E03.mkv", "Show Name", 0, 0, 0, 1, 3, 0},
		{"Show Name/Season 01 (2008)/03 - The Name.mkv", "Show Name", 0, 0, 0, 1, 3, 0},
		{"Show Name/Season 1/03.mkv", "Show Name", 0, 0, 0, 1, 3, 0},
		{"Show Name/Show Name - Season 1 - Episode 04.mkv", "Show Name", 0, 0, 0, 1, 4, 0},
		// Shows sorted into folders.
		{"Anime/Show Name/Season 1/Show Name S01E01.mkv", "Show Name", 0, 0, 0, 1, 1, 0},
		{"Extras/Season 1/Extras - S01E01.mkv", "Extras", 0, 0, 0, 1, 1, 0},
		// More than two episodes, and a height that is not one.
		{"Lost/Lost.S01E01-E02-E03.mkv", "Lost", 0, 0, 0, 1, 1, 3},
		{"Lost/Lost.S01E01E02E03.mkv", "Lost", 0, 0, 0, 1, 1, 3},
		{"Lost/Lost.S01E05-720p.mkv", "Lost", 0, 0, 0, 1, 5, 0},
		// How anime groups name them; a bare number is no episode.
		{"[Group] Some Anime - 05 (1080p) [ABCD1234].mkv", "Some Anime", 0, 0, 0, 1, 5, 0},
		{"[Group] Some Anime S2 - 05v2 [1080p].mkv", "Some Anime", 0, 0, 0, 2, 5, 0},
		{"Some Anime/Some Anime - 105.mkv", "Some Anime", 0, 0, 0, 0, 0, 0},
		// A tag that starts with a number is no second episode.
		{"Some Show/Season 1/Some Show S01E02-4K.mkv", "Some Show", 0, 0, 0, 1, 2, 0},
		{"Some Show/Season 1/Some Show S01E01-10bit.mkv", "Some Show", 0, 0, 0, 1, 1, 0},
		{"Some Show/Season 1/Some Show S01E01-02.mkv", "Some Show", 0, 0, 0, 1, 1, 2},
		{"Some Show/Season 1/Some Show S01E01-02E03.mkv", "Some Show", 0, 0, 0, 1, 1, 3},
		{"Some Show/Season 1/Some Show S01E01-E02v2.mkv", "Some Show", 0, 0, 0, 1, 1, 2},
		// No episode number anywhere.
		{"Some Show/Behind it all.mkv", "Some Show", 0, 0, 0, 0, 0, 0},
	}
	for _, c := range cases {
		p := Parse(c.path, Shows)
		if p.Title != c.title || p.Year != c.year || p.TMDB != c.tmdb || p.TVDB != c.tvdb ||
			p.Season != c.season || p.Episode != c.episode || p.EpisodeEnd != c.end {
			t.Errorf("%s: got %q %d tmdb %d tvdb %d S%dE%d-%d; want %q %d tmdb %d tvdb %d S%dE%d-%d",
				c.path, p.Title, p.Year, p.TMDB, p.TVDB, p.Season, p.Episode, p.EpisodeEnd,
				c.title, c.year, c.tmdb, c.tvdb, c.season, c.episode, c.end)
		}
	}
}

func TestEpisodeExtrasSkipped(t *testing.T) {
	if p := Parse("Show/Season 1/Show - S01E01-sample.mkv", Shows); !p.Skip {
		t.Error("a sample was not skipped")
	}
	if p := Parse("Show/Season 1/Show - S01E05 - Interview.mkv", Shows); p.Skip || p.Episode != 5 {
		t.Errorf("an episode called Interview was read as an extra: %+v", p)
	}
	if p := Parse("Show/Season 1/Show - S01E05-interview.mkv", Shows); !p.Skip {
		t.Error("an episode's interview was not skipped")
	}
	if p := Parse("Show/Extras/Show - Interview.mkv", Shows); !p.Skip {
		t.Error("an extras folder was not skipped")
	}
}
