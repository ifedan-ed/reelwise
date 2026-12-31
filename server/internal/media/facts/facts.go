// Package facts names what a library file is, in the words on a film's box:
// 4K, Dolby Vision, HDR10, Dolby Atmos. The TV apps show them beside the
// year on Home and on the player's info screen.
package facts

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"movienight/server/internal/media/probe"
)

// dolbyVision is how a release's file name says it holds Dolby Vision. The
// probe does not keep that, only the HDR10 picture under it.
var dolbyVision = regexp.MustCompile(`(?i)(^|[^a-z0-9])(dv|dovi|dolby[ ._-]?vision)([^a-z0-9]|$)`)

// Picture is the file's video stream: the first that is not a cover.
func Picture(p *probe.Probe) (probe.Stream, bool) {
	for _, s := range p.Of("video") {
		if !slices.Contains([]string{"mjpeg", "png", "bmp", "gif"}, s.Codec) {
			return s, true
		}
	}
	return probe.Stream{}, false
}

// Size is the picture's size as a TV names it, by its width first: a
// 1920 x 800 film is still 1080p. The TV app's resolutionBadge is the same.
func Size(s probe.Stream) string {
	switch w, h := s.Width, s.Height; {
	case w <= 0 || h <= 0:
		return ""
	case w >= 3200 || h >= 1800:
		return "4K"
	case w >= 1800 || h >= 1000:
		return "1080p"
	case w >= 1200 || h >= 700:
		return "720p"
	case h >= 560:
		return "576p"
	}
	return "SD"
}

// HDR is the picture's high dynamic range: Dolby Vision, HDR10, HLG or "".
// Dolby Vision goes by the file's name, and only for a picture that can
// hold it (HEVC or AV1 in ten bits): "DV" is also a camera's tape.
func HDR(s probe.Stream, file string) string {
	ten := s.BitDepth >= 10 || strings.Contains(s.PixFmt, "10")
	if ten && (s.Codec == "hevc" || s.Codec == "av1") && dolbyVision.MatchString(path.Base(file)) {
		return "Dolby Vision"
	}
	switch s.Transfer {
	case "smpte2084":
		return "HDR10"
	case "arib-std-b67":
		return "HLG"
	}
	return ""
}

// Sound is the audio stream that plays: index, else the file's default,
// else its first.
func Sound(p *probe.Probe, index int) (probe.Stream, bool) {
	all := p.Of("audio")
	if len(all) == 0 {
		return probe.Stream{}, false
	}
	for _, s := range all {
		if s.Index == index {
			return s, true
		}
	}
	for _, s := range all {
		if s.Default {
			return s, true
		}
	}
	return all[0], true
}

// SoundName is the format as a receiver's display names it.
func SoundName(s probe.Stream) string {
	switch {
	case strings.Contains(s.Profile, "Atmos"):
		return "Dolby Atmos"
	case strings.Contains(s.Profile, "DTS:X"):
		return "DTS:X"
	case strings.HasPrefix(s.Profile, "DTS-HD"):
		return "DTS-HD"
	case strings.HasPrefix(s.Codec, "pcm_"):
		return "PCM"
	}
	if n, ok := map[string]string{"truehd": "TrueHD", "dts": "DTS", "eac3": "Dolby Digital+", "ac3": "Dolby Digital",
		"aac": "AAC", "flac": "FLAC", "mp3": "MP3", "alac": "ALAC"}[s.Codec]; ok {
		return n
	}
	// The others are named by a word, such as Vorbis.
	if s.Codec == "" {
		return ""
	}
	return strings.ToUpper(s.Codec[:1]) + s.Codec[1:]
}

// Labels are the few words Home shows: the picture's size, its HDR, and
// the sound when there is something to say about it (a cinema format, or
// surround).
func Labels(p *probe.Probe, file string) []string {
	out := []string{}
	if v, ok := Picture(p); ok {
		for _, l := range []string{Size(v), HDR(v, file)} {
			if l != "" {
				out = append(out, l)
			}
		}
	}
	if a, ok := Sound(p, -1); ok {
		switch n := SoundName(a); {
		case slices.Contains([]string{"Dolby Atmos", "TrueHD", "DTS:X", "DTS-HD"}, n):
			out = append(out, n)
		case a.Channels == 8:
			out = append(out, "7.1")
		case a.Channels == 6:
			out = append(out, "5.1")
		}
	}
	return out
}
