package facts_test

import (
	"slices"
	"testing"

	"movienight/server/internal/media/facts"
	"movienight/server/internal/media/probe"
)

func TestLabels(t *testing.T) {
	video := func(codec string, w, h, bits int, transfer string) probe.Stream {
		return probe.Stream{Type: "video", Codec: codec, Width: w, Height: h, BitDepth: bits, Transfer: transfer}
	}
	audio := func(i int, codec, profile string, ch int, def bool) probe.Stream {
		return probe.Stream{Index: i, Type: "audio", Codec: codec, Profile: profile, Channels: ch, Default: def}
	}
	for _, c := range []struct {
		file    string
		streams []probe.Stream
		want    []string
	}{
		{"/m/Dune Part One 2021 UHD BluRay 1080p DD Atmos 5 1 DoVi HDR10 x265.mkv",
			[]probe.Stream{video("hevc", 1920, 800, 10, "smpte2084"), audio(1, "eac3", "Dolby Digital Plus + Dolby Atmos", 6, true)},
			[]string{"1080p", "Dolby Vision", "Dolby Atmos"}},
		{"/m/John.Wick.2160p.DV.HDR10+.mkv",
			[]probe.Stream{video("hevc", 3840, 1600, 10, "smpte2084"), audio(1, "truehd", "Dolby TrueHD + Dolby Atmos", 8, false)},
			[]string{"4K", "Dolby Vision", "Dolby Atmos"}},
		// A camera's tape, and a folder's name, are not Dolby Vision.
		{"/m/DV/Holiday.DV.avi", []probe.Stream{video("mpeg4", 720, 576, 8, ""), audio(1, "pcm_s16le", "", 2, true)}, []string{"576p"}},
		{"/m/DoVi/Greyhound.HDR.mkv", []probe.Stream{video("hevc", 1920, 1080, 10, "smpte2084")}, []string{"1080p", "HDR10"}},
		{"/m/Match.mkv", []probe.Stream{video("hevc", 1280, 720, 10, "arib-std-b67"), audio(1, "ac3", "", 6, true)}, []string{"720p", "HLG", "5.1"}},
		// The default sound counts, not the commentary before it; a cover is not the picture.
		{"/m/Old.mkv", []probe.Stream{video("png", 4000, 6000, 8, ""), video("h264", 640, 480, 8, "bt709"),
			audio(2, "aac", "LC", 2, false), audio(3, "dts", "DTS-HD MA", 6, true)}, []string{"SD", "DTS-HD"}},
		{"/m/Silent.mkv", nil, []string{}},
	} {
		if got := facts.Labels(&probe.Probe{Streams: c.streams}, c.file); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.file, got, c.want)
		}
	}
}

func TestSoundName(t *testing.T) {
	for codec, want := range map[string]string{"aac": "AAC", "eac3": "Dolby Digital+", "pcm_s24le": "PCM", "vorbis": "Vorbis", "": ""} {
		if got := facts.SoundName(probe.Stream{Codec: codec}); got != want {
			t.Errorf("%q: %q, want %q", codec, got, want)
		}
	}
}
