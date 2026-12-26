// Package naming reads what a video file is from its path: a film's title
// and year, or a show's title with the season and episode, and any TMDB,
// IMDb or TVDB id written into a folder or file name.
//
// It understands the layouts people actually have on disk: Radarr's and
// Sonarr's ("Film (2010) [tmdbid-27205]/Film (2010) - 1080p.mkv",
// "Show (2008) {tvdb-81189}/Season 01/Show - S01E01 - Pilot.mkv"), Plex's
// and Jellyfin's ("{tmdb-123}", "[imdbid-tt0137523]"), and scene release
// names ("Film.Name.2010.1080p.BluRay.x264-GROUP.mkv"). It is pure string
// work with no file system access, so the scanner and the tests share it.
package naming

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a library holds; it decides how a path is read.
type Kind string

const (
	Movies Kind = "movies"
	Shows  Kind = "shows"
)

// Parsed is what a path says about its video.
type Parsed struct {
	Title string
	Year  int // 0 when the name has none
	// The ids written in the names, the nearest folder first. Any of them
	// settles the match without a search.
	TMDB int
	IMDb string // "tt0137523"
	TVDB int
	// Shows only. EpisodeEnd is the last episode of a multi-episode file
	// ("S01E01-E02"); 0 for a single episode.
	Season, Episode, EpisodeEnd int
	// Skip is set for files that are not the film or episode itself:
	// trailers, samples, extras. The scanner leaves them out.
	Skip bool
}

var (
	// Ids in folder or file names: [tmdbid-123], {tmdb-123}, [tmdb=123],
	// (imdbid-tt123), {imdb-tt123}, [tvdbid-123], {tvdb-123}.
	tmdbRe = regexp.MustCompile(`(?i)[\[{(]tmdb(?:id)?[-=: ]?(\d{1,9})[\]})]`)
	imdbRe = regexp.MustCompile(`(?i)[\[{(]imdb(?:id)?[-=: ]?(tt\d{5,10})[\]})]`)
	tvdbRe = regexp.MustCompile(`(?i)[\[{(]tvdb(?:id)?[-=: ]?(\d{1,9})[\]})]`)
	// A bare IMDb id anywhere in a scene name ("Film.2010.tt0137523.mkv").
	bareIMDbRe = regexp.MustCompile(`(?i)\b(tt\d{7,10})\b`)
	anyIDRe    = regexp.MustCompile(`(?i)[\[{(](?:tmdb|imdb|tvdb)(?:id)?[-=: ]?[a-z]*\d+[\]})]`)

	// Season and episode: S01E02, s1e2, S01E02E03, S01E02-E03, S01E02-03,
	// S01.E02, S01 E02, 1x02, 1x02-1x03.
	sxeRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,3})[ ._-]?e(\d{1,4})(?:(?:[-_ ]?e|-)(\d{1,4}))?`)
	xRe      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{2,3})(?:[-_]\d{1,2}x(\d{2,3}))?(?:[^a-z0-9]|$)`)
	epOnlyRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:e|ep|episode)[ ._-]?(\d{1,4})(?:[^a-z0-9]|$)`)
	// More episodes of the same file after the first two: "-E03", "E03".
	moreRe = regexp.MustCompile(`(?i)^[-_ ]?e(\d{1,4})`)
	// "Season 1 Episode 4", "Season 1 - Episode 04".
	wordsRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])season[ ._-]*(\d{1,3})[ ._,-]*(?:episode|ep)[ ._-]*(\d{1,4})(?:[^a-z0-9]|$)`)
	// "03 - The Name", "03.The.Name", "03": a file in a season's folder.
	leadingRe = regexp.MustCompile(`^(\d{1,3})(?:\s*[-._]|\s*$)`)
	// "[Group] Show - 05 (1080p)", "[Group] Show - 05v2 [1080p]": how anime
	// groups name an episode. The group in front is what tells it from a
	// title with a number in it.
	groupRe = regexp.MustCompile(`^\[[^\]]+\][ _]*[^\[(].*?[ _]-[ _](\d{2})(?:v\d)?(?:[ _]*[\[(]|[ _]*$)`)
	// "Season 1", "Season 01 (2008)", "S01", "S01.1080p.WEB", "Specials" as a
	// folder.
	seasonDirRe = regexp.MustCompile(`(?i)^(?:season|series|saison|staffel|temporada)[ ._-]*(\d{1,3})(?:[^0-9].*)?$|^s(\d{1,3})(?:[ ._\[(-].*)?$`)
	// A season at the end of a show's name, as a downloaded season's folder
	// has it once its tags are cut: "Show S01", "Show S01-S05", "Show Season
	// 1", "Show (Season 2)", "Show Seasons 1-5", "Show Season 1 Complete".
	showSeasonRe = regexp.MustCompile(`(?i)[ ._-]+\(?(?:s(\d{1,3})(?:[ ._]?-[ ._]?s?\d{1,3})?|seasons?[ ._-]*(\d{1,3})(?:[ ._]?-[ ._]?\d{1,3})?)\)?(?:[ ._-]+(?:complete|\(?(?:19|20)\d\d\)?))*$`)
	// A folder of several films, not of one: "Movies 2010", "The Matrix
	// Trilogy (1999)".
	filmsRe = regexp.MustCompile(`(?i)^(?:movies|films)\b|\b(?:collection|trilogy|quadrilogy|tetralogy|duology|anthology|box ?set)\b`)
	// Folders inside a film's own: a part's, or a Blu-ray's.
	insideFilmRe = regexp.MustCompile(`(?i)^(?:(?:cd|dis[ck]|part|dvd)[ ._-]*\d{1,2}|bdmv|stream)$`)
	// "www.site.com - Film": who shared it.
	siteRe     = regexp.MustCompile(`(?i)^\[?\s*www\.[a-z0-9-]+\.[a-z]{2,6}\s*\]?[\s._-]*`)
	specialsRe = regexp.MustCompile(`(?i)^specials?$`)

	// A year in a name: 1900 to 2099, standing on its own.
	yearRe = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d\d)(?:[^0-9]|$)`)
	// Brackets around a year: "(2010)" or "[2010]".
	bracketYearRe = regexp.MustCompile(`[(\[]((?:19|20)\d\d)[)\]]`)
	spacesRe      = regexp.MustCompile(`\s+`)
	bracketsRe    = regexp.MustCompile(`\[[^\]]*\]|\{[^}]*\}`)
	// Trailing punctuation left over once tags are cut.
	trimSet = " -_.,([{"
)

// tags are words that start the technical part of a scene name: everything
// from the first one on is not the title. Matched as whole words, any case.
var tags = map[string]bool{
	"2160p": true, "1080p": true, "1080i": true, "720p": true, "576p": true, "480p": true, "4k": true, "uhd": true,
	"bluray": true, "blu-ray": true, "bdrip": true, "brrip": true, "bdremux": true, "remux": true, "web": true,
	"web-dl": true, "webdl": true, "webrip": true, "hdtv": true, "pdtv": true, "dvdrip": true, "dvd": true,
	"dvdscr": true, "hdrip": true, "hdcam": true, "cam": true, "x264": true, "x265": true, "h264": true,
	"h265": true, "h.264": true, "h.265": true, "hevc": true, "avc": true, "xvid": true, "divx": true, "av1": true,
	"10bit": true, "8bit": true, "hdr": true, "hdr10": true, "dv": true, "dovi": true, "sdr": true, "aac": true,
	"ac3": true, "eac3": true, "dts": true, "dts-hd": true, "truehd": true, "atmos": true, "ddp5": true,
	"dd5": true, "flac": true, "proper": true, "repack": true, "extended": true, "unrated": true, "uncut": true,
	"remastered": true, "imax": true, "multi": true, "dubbed": true, "subbed": true, "internal": true,
	"limited": true, "complete": true, "nf": true, "amzn": true, "dsnp": true, "hmax": true, "atvp": true,
}

// wordTags are the tags that are also ordinary words of titles ("A Complete
// Unknown", "Cam", "Web of Lies"): they start the technical part only where
// that is plain (startsTags).
var wordTags = map[string]bool{"web": true, "cam": true, "dvd": true, "dv": true, "proper": true, "extended": true,
	"uncut": true, "imax": true, "multi": true, "internal": true, "limited": true, "complete": true}

// startsTags reports whether the technical part of a name starts at words[i].
// A tag that is also a word does so only after the first word, with no year
// still to come, and followed by nothing, another tag or "Cut"/"Edition".
func startsTags(words []string, i int) bool {
	w := strings.ToLower(words[i])
	// "1080p-GROUP": the group follows the last tag.
	if t, _, ok := strings.Cut(w, "-"); ok && tags[t] && !wordTags[t] {
		return true
	}
	if !tags[w] && !strings.HasPrefix(w, "ddp") {
		return false
	}
	if !wordTags[w] {
		return true
	}
	if i == 0 {
		return false
	}
	for _, later := range words[i+1:] {
		if _, ok := asYear(later); ok {
			return false
		}
	}
	if i+1 == len(words) {
		return true
	}
	next := strings.ToLower(words[i+1])
	return tags[next] || next == "cut" || next == "edition" || strings.HasPrefix(next, "ddp")
}

// extraWords mark a file or folder of extras: a trailer, a sample, a
// featurette. Matched against the name of a folder inside a film's or a
// show's, or a file name's last "-word" (Plex's and Jellyfin's
// "Film-trailer.mkv").
var extraWords = map[string]bool{
	"trailer": true, "trailers": true, "sample": true, "samples": true, "extra": true, "extras": true,
	"featurette": true, "featurettes": true, "behindthescenes": true, "behind the scenes": true,
	"deleted scenes": true, "deleted": true, "deletedscenes": true, "interview": true, "interviews": true,
	"scene": true, "scenes": true, "short": true, "shorts": true, "other": true, "others": true, "clip": true,
	"clips": true, "bonus": true,
}

// Parse reads rel, a video's path relative to its library folder (forward
// slashes), as a film or an episode by the library's kind.
func Parse(rel string, kind Kind) Parsed {
	rel = strings.Trim(path.Clean(strings.ReplaceAll(rel, "\\", "/")), "/")
	dirs := strings.Split(rel, "/")
	file := dirs[len(dirs)-1]
	dirs = dirs[:len(dirs)-1]
	stem := strings.TrimSuffix(file, path.Ext(file))

	var p Parsed
	if isExtra(stem, dirs, kind) {
		p.Skip = true
	}
	// Ids: the file first, then folders from the nearest up, so a file's own
	// id wins over its folder's.
	for i := len(dirs); i >= 0; i-- {
		name := stem
		if i < len(dirs) {
			name = dirs[i]
		}
		ids(name, &p)
	}
	if kind == Shows {
		parseEpisode(stem, dirs, &p)
		return p
	}
	parseFilm(stem, dirs, &p)
	return p
}

func ids(name string, p *Parsed) {
	if p.TMDB == 0 {
		if m := tmdbRe.FindStringSubmatch(name); m != nil {
			p.TMDB, _ = strconv.Atoi(m[1])
		}
	}
	if p.IMDb == "" {
		if m := imdbRe.FindStringSubmatch(name); m != nil {
			p.IMDb = strings.ToLower(m[1])
		} else if m := bareIMDbRe.FindStringSubmatch(name); m != nil {
			p.IMDb = strings.ToLower(m[1])
		}
	}
	if p.TVDB == 0 {
		if m := tvdbRe.FindStringSubmatch(name); m != nil {
			p.TVDB, _ = strconv.Atoi(m[1])
		}
	}
}

// alwaysExtra are the words that mark an extra after a dot too, and as a
// folder anywhere: no film or show is just called that.
var alwaysExtra = map[string]bool{"sample": true, "samples": true, "trailer": true, "trailers": true}

func isExtra(stem string, dirs []string, kind Kind) bool {
	for i, d := range dirs {
		d = strings.ToLower(strings.TrimSpace(d))
		// The first folder is a film's or show's own, or one films are sorted
		// into ("Extras", the show; "Shorts"): not a folder of extras.
		if alwaysExtra[d] || (i > 0 && extraWords[d]) {
			return true
		}
		if i == 0 && extraWords[d] && kind == Shows && len(dirs) == 1 && !hasEpisode(stem) {
			return true
		}
	}
	low := strings.ToLower(stem)
	if i := strings.LastIndexAny(low, "-._"); i >= 0 {
		// "Film-short" is an extra; "The.Big.Short" and "The.Others" are films.
		w := strings.TrimSpace(low[i+1:])
		// "Show - S01E05 - Interview" is an episode of that name.
		named := kind == Shows && low[i] == '-' && strings.HasPrefix(low[i+1:], " ") && hasEpisode(low[:i])
		if !named && (alwaysExtra[w] || (low[i] == '-' && extraWords[w])) {
			return true
		}
	}
	return low == "sample" || strings.HasPrefix(low, "sample-") || strings.HasPrefix(low, "sample.")
}

// ExtraName reports whether a video's file name alone makes it a trailer, a
// sample or another extra beside the film.
func ExtraName(file string) bool {
	return isExtra(strings.TrimSuffix(file, path.Ext(file)), nil, Shows)
}

func hasEpisode(stem string) bool { return sxeRe.MatchString(stem) || xRe.MatchString(stem) }

// parseFilm takes the title from the film's own folder when that folder
// names it (it carries a year or an id: Radarr's layout), else from the
// file name (a scene name in a flat folder). A folder of several films
// never names one.
func parseFilm(stem string, dirs []string, p *Parsed) {
	for len(dirs) > 0 {
		last := strings.TrimSpace(dirs[len(dirs)-1])
		if strings.EqualFold(last, "VIDEO_TS") {
			// A DVD's folder: the film is cut into pieces of a gigabyte that
			// are nothing on their own. Its name is not searched for.
			return
		}
		if !insideFilmRe.MatchString(last) {
			break
		}
		dirs = dirs[:len(dirs)-1]
	}
	title, year := titleYear(stem)
	if len(dirs) > 0 {
		folder := dirs[len(dirs)-1]
		several := filmsRe.MatchString(folder) && title != "" && (year > 0 || !anyIDRe.MatchString(folder) && filmsRe.FindStringIndex(folder)[0] == 0)
		if t, y := titleYear(folder); !several && t != "" && (y > 0 || anyIDRe.MatchString(folder)) {
			p.Title, p.Year = t, y
			return
		}
	}
	p.Title, p.Year = title, year
	if p.Title == "" && len(dirs) > 0 {
		// A file named only "1080p.mkv" or "movie.mkv" in its film's folder.
		p.Title, p.Year = titleYear(dirs[len(dirs)-1])
	}
}

// parseEpisode finds the season and episode in the file name (or the
// season in its folders), and the show from the show's folder: the one
// above the season's, or the first folder under the library, or, for files
// straight in the library folder, the part of the file name before the
// episode number.
func parseEpisode(stem string, dirs []string, p *Parsed) {
	stem = siteRe.ReplaceAllString(stem, "")
	cut := -1
	switch {
	case sxeRe.MatchString(stem):
		m := sxeRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode, cut = atoi(stem[m[2]:m[3]]), atoi(stem[m[4]:m[5]]), m[0]
		if m[6] >= 0 && !unit(stem[m[6]-1], stem[m[7]:]) {
			p.EpisodeEnd = atoi(stem[m[6]:m[7]])
			for rest := stem[m[7]:]; ; {
				n := moreRe.FindStringSubmatchIndex(rest)
				if n == nil {
					break
				}
				p.EpisodeEnd = max(p.EpisodeEnd, atoi(rest[n[2]:n[3]]))
				rest = rest[n[1]:]
			}
		}
	case xRe.MatchString(stem):
		m := xRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode, cut = atoi(stem[m[2]:m[3]]), atoi(stem[m[4]:m[5]]), m[0]
		if m[6] >= 0 {
			p.EpisodeEnd = atoi(stem[m[6]:m[7]])
		}
	case wordsRe.MatchString(stem):
		m := wordsRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode, cut = atoi(stem[m[2]:m[3]]), atoi(stem[m[4]:m[5]]), m[0]
	case epOnlyRe.MatchString(stem):
		// "Episode 3" inside a "Season 2" folder.
		m := epOnlyRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode, cut = -1, atoi(stem[m[2]:m[3]]), m[0]
	case groupRe.MatchString(stem):
		m := groupRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode, cut = -1, atoi(stem[m[2]:m[3]]), m[2]
	case leadingRe.MatchString(stem):
		// Only in a season's folder: checked below, once it is known.
		m := leadingRe.FindStringSubmatchIndex(stem)
		p.Season, p.Episode = -1, atoi(stem[m[2]:m[3]])
	}
	if p.EpisodeEnd <= p.Episode {
		p.EpisodeEnd = 0
	}
	// The season folder, when the name left the season out (or to check it).
	seasonDir := -1
	for i := len(dirs) - 1; i >= 0; i-- {
		d := strings.TrimSpace(dirs[i])
		if m := seasonDirRe.FindStringSubmatch(d); m != nil {
			if p.Season < 0 {
				p.Season = atoi(m[1] + m[2])
			}
			seasonDir = i
			break
		}
		if specialsRe.MatchString(d) {
			if p.Season < 0 {
				p.Season = 0
			}
			seasonDir = i
			break
		}
	}
	// The show's folder: the one above the season's, so shows can be sorted
	// into folders of their own ("Anime/Show/Season 1"); without a season
	// folder the first one under the library. None when the season's folder
	// is the first (a library pointed at one show).
	named := -1 // the season in the show's own name
	if len(dirs) > 0 && seasonDir != 0 {
		p.Title, p.Year = titleYear(dirs[max(seasonDir-1, 0)])
		p.Title, named = showSeason(p.Title)
	}
	if p.Title == "" && cut > 0 {
		var n int
		p.Title, p.Year = titleYear(stem[:cut])
		if p.Title, n = showSeason(p.Title); named < 0 {
			named = n
		}
	}
	if p.Season < 0 {
		switch {
		case named >= 0:
			p.Season = named
		case groupRe.MatchString(stem):
			p.Season = 1 // a group leaves the season out of a show's first
		default:
			p.Season, p.Episode = 0, 0 // an episode number with no season anywhere
		}
	}
}

// showSeason cuts the season off a show's name ("Show S01", "Show Season
// 1"), and says which it was (the first of several); -1 when none was there.
func showSeason(title string) (string, int) {
	m := showSeasonRe.FindStringSubmatchIndex(title)
	if m == nil || m[0] == 0 {
		return title, -1
	}
	n := ""
	if m[2] >= 0 {
		n = title[m[2]:m[3]]
	} else {
		n = title[m[4]:m[5]]
	}
	return clean(title[:m[0]]), atoi(n)
}

// unit reports whether what follows a number makes it something else than
// an episode: a picture's height ("S01E05-720p") or, with no E before it,
// any other tag that starts with a number ("S01E05-4K", "-10bit").
func unit(before byte, rest string) bool {
	if rest == "" {
		return false
	}
	c := rest[0] | 0x20
	return c == 'p' || c == 'i' || (rest[0] >= '0' && rest[0] <= '9') ||
		(before == '-' && c >= 'a' && c <= 'z' && !moreRe.MatchString(rest))
}

// titleYear cleans a folder or file name into a title and its year.
// The year is the last free-standing year in the name, unless that would
// leave no title ("1917 (2019)" is 1917 from 2019; "2012.mkv" is "2012").
// Everything after the year, or from the first technical tag, is dropped.
func titleYear(name string) (string, int) {
	name = siteRe.ReplaceAllString(name, "")
	name = anyIDRe.ReplaceAllString(name, " ")
	name = bareIMDbRe.ReplaceAllString(name, " ")
	// Square and curly brackets hold tags and release groups ("[1080p]",
	// "[Group]"), except a bracketed year, which is kept.
	name = bracketsRe.ReplaceAllStringFunc(name, func(m string) string {
		if bracketYearRe.MatchString(m) && len(m) == 6 {
			return m
		}
		return " "
	})
	// A bracketed year is the surest: "Blade Runner 2049 (2017)".
	if m := bracketYearRe.FindStringSubmatchIndex(name); m != nil {
		title := clean(name[:m[0]])
		if title != "" {
			return title, atoi(name[m[2]:m[3]])
		}
	}
	words := splitWords(name)
	// Cut at the first tag word.
	for i := range words {
		if startsTags(words, i) {
			words = words[:i]
			break
		}
	}
	// The last year that leaves a title before it.
	for i := len(words) - 1; i >= 1; i-- {
		if y, ok := asYear(words[i]); ok {
			title := clean(strings.Join(words[:i], " "))
			if title != "" {
				return title, y
			}
		}
	}
	return clean(strings.Join(words, " ")), 0
}

// splitWords splits on spaces, or on dots and underscores when the name
// uses those instead of spaces (a scene name). "Mr. Robot" keeps its dot.
func splitWords(name string) []string {
	if !strings.Contains(strings.TrimSpace(name), " ") || strings.Count(name, ".")+strings.Count(name, "_") > strings.Count(name, " ") {
		name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	}
	return strings.Fields(name)
}

func asYear(w string) (int, bool) {
	w = strings.Trim(w, "()[]-,")
	if len(w) != 4 || !yearRe.MatchString(w) {
		return 0, false
	}
	return atoi(w), true
}

func clean(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	s = spacesRe.ReplaceAllString(s, " ")
	s = strings.Trim(s, trimSet)
	s = strings.TrimSuffix(s, " -")
	return strings.TrimSpace(s)
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }
