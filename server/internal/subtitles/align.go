package subtitles

// Aligning a subtitle found online with the film it was added to.
//
// A subtitle site's file is timed on the release its maker had, which is
// often not the file in the library: a studio logo or a recap more or less
// at the start moves every line by the same few seconds (A River Runs
// Through It: two sites' English files 10.8 s early against the film's own
// English track, measured 2026-12-13). Where the film has a text subtitle
// track of its own, the lines both files share (the same words) say by how
// much: the median of their start times' differences becomes the track's
// delay, so it plays in step without anyone pressing [ and ].
//
// Only a steady offset is corrected. A file made for another frame rate
// drifts (its offset grows through the film); no single delay fits it, so
// it is left as it is.

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Alignment thresholds.
const (
	// alignMinLines: at least this many lines in common, and alignMinShare
	// of the subtitle's lines, before an offset is believed.
	alignMinLines = 30
	alignMinShare = 0.2
	// alignMinText: lines shorter than this (normalised) are too common to
	// identify ("yes", "come on") and are left out of the matching.
	alignMinText = 12
	// alignSpread: the middle half of the differences must lie within this
	// many seconds of each other (the lines really agree).
	alignSpread = 0.5
	// alignRough: a track far off may be rougher, by this share of its
	// offset (at most alignDrift): 10 s late, a second's spread still leaves
	// it far better moved than as it was.
	alignRough = 0.1
	// alignDrift: the offset at the start and at the end of the film may
	// differ by at most this much (more is another frame rate).
	alignDrift = 1.0
	// alignMin: an offset smaller than this is already in step.
	alignMin = 0.25
)

// cue is one line's start (seconds) and its normalised words.
type cue struct {
	start float64
	text  string
}

var (
	vttTime = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{3})\s+-->`)
	vttTag  = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)
)

// webvttCues reads a WebVTT (or SubRip) file's lines.
func webvttCues(body string) []cue {
	var out []cue
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		m := vttTime.FindStringSubmatch(strings.TrimSpace(lines[i]))
		if m == nil {
			continue
		}
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		ss, _ := strconv.Atoi(m[3])
		ms, _ := strconv.Atoi(m[4])
		start := float64(h*3600+mm*60+ss) + float64(ms)/1000
		var text []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			text = append(text, lines[i])
		}
		if t := normalise(strings.Join(text, " ")); len(t) >= alignMinText {
			out = append(out, cue{start, t})
		}
	}
	return out
}

// normalise keeps a line's letters and digits, lower case, single spaces.
func normalise(s string) string {
	s = vttTag.ReplaceAllString(s, " ")
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		case unicode.IsSpace(r):
			space = true
		}
	}
	return b.String()
}

// Alignment is what aligning found.
type Alignment struct {
	Delay   float64 // seconds to give the track (positive shows its lines later)
	Matched int     // lines in common with the reference
	OK      bool    // a steady offset, believed: set Delay
	Why     string  // in words, for the log
}

// Align measures how far subtitle (WebVTT) runs from reference (the film's
// own text track, WebVTT).
func Align(subtitle, reference string) Alignment {
	sub, ref := webvttCues(subtitle), webvttCues(reference)
	at := make(map[string]float64, len(ref))
	seen := map[string]bool{}
	for _, c := range ref {
		if seen[c.text] {
			delete(at, c.text) // said twice: no telling which
			continue
		}
		seen[c.text] = true
		at[c.text] = c.start
	}
	var diffs []float64
	for _, c := range sub {
		if r, ok := at[c.text]; ok {
			diffs = append(diffs, r-c.start)
		}
	}
	a := Alignment{Matched: len(diffs)}
	if len(diffs) < alignMinLines || float64(len(diffs)) < alignMinShare*float64(len(sub)) {
		a.Why = "too few lines in common"
		return a
	}
	fifth := max(1, len(diffs)/5)
	first, last := median(diffs[:fifth]), median(diffs[len(diffs)-fifth:])
	sorted := append([]float64(nil), diffs...)
	sort.Float64s(sorted)
	q1, q3 := sorted[len(sorted)/4], sorted[len(sorted)*3/4]
	switch {
	case q3-q1 > max(alignSpread, min(alignRough*math.Abs(median(sorted)), alignDrift)):
		a.Why = "the lines disagree"
	case last-first > alignDrift || first-last > alignDrift:
		a.Why = "the offset drifts (another frame rate)"
	default:
		a.Delay = float64(int(median(sorted)*10+copysignHalf(median(sorted)))) / 10
		if a.Delay > -alignMin && a.Delay < alignMin {
			a.Why = "already in step"
			a.Delay = 0
			return a
		}
		a.OK = true
		a.Why = "a steady offset"
	}
	return a
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// copysignHalf rounds to the nearest tenth away from zero.
func copysignHalf(x float64) float64 {
	if x < 0 {
		return -0.5
	}
	return 0.5
}
