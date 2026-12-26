package engine

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
)

// Kinds of file people have that once did not play.

func makeClip(t *testing.T, name string, args ...string) (string, *probe.Probe) {
	t.Helper()
	mediatest.FFmpeg(t)
	file := filepath.Join(t.TempDir(), name)
	all := append([]string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=20"}, args...)
	if out, err := exec.Command("ffmpeg", append(all, file)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	p, err := probe.Runner{}.Run(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	return file, p
}

// everySegment plays r from the start, then again from its end, and
// checks each segment is there and begins at the time the playlist gives it.
func everySegment(t *testing.T, r Request) {
	t.Helper()
	e := newEngine(t, 1)
	ctx := context.Background()
	_, starts, _, err := e.layout(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(starts) < 3 {
		t.Fatalf("segments at %v", starts)
	}
	// clock is when a segment's picture begins by its own numbers. A player
	// keeps the init segment it read first, so every run must agree on them.
	clock := map[int]float64{}
	check := func(r Request, n int) {
		t.Helper()
		seg, err := e.Segment(ctx, r, n)
		if err != nil {
			t.Fatalf("segment %d of %d: %v", n, len(starts), err)
		}
		init, err := e.Init(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		// 0.03: the AAC encoder's priming moves a run from the start a little.
		if pts, _ := segmentInfo(t, init, seg); n > 0 && math.Abs(pts-starts[n]) > 0.03 {
			t.Errorf("segment %d begins at %.3f, the playlist says %.3f", n, pts, starts[n])
		}
		tracks, err := readTracks(init)
		if err != nil {
			t.Fatal(err)
		}
		own, err := pieceStart(seg, tracks)
		if err != nil {
			t.Fatal(err)
		}
		if first, ok := clock[n]; ok && math.Abs(own-first) > 0.002 {
			t.Errorf("segment %d is at %.3f in a run from the start and %.3f after a seek", n, first, own)
		}
		clock[n] = own
		for _, at := range decodeTimes(t, seg) {
			if at < 0 {
				t.Errorf("segment %d has a decode time before zero: %d", n, at)
			}
		}
	}
	for n := range starts {
		check(r, n)
	}
	r.Play += "-seek"
	// The last one: a run starts up to backfill seconds before the seek, so
	// one to the middle of a short clip would start at its beginning.
	check(r, len(starts)-1)
}

// decodeTimes is every fragment's decode time (tfdt), as a signed number.
func decodeTimes(t *testing.T, seg string) []int64 {
	t.Helper()
	b, err := os.ReadFile(seg)
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	for _, moof := range boxesOf(b, 0, len(b)) {
		if moof.kind != "moof" {
			continue
		}
		for _, traf := range boxesOf(b, moof.body, moof.end) {
			for _, c := range boxesOf(b, traf.body, traf.end) {
				if c.kind == "tfdt" && b[c.body] == 1 {
					out = append(out, int64(binary.BigEndian.Uint64(b[c.body+4:])))
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s has no decode times", seg)
	}
	return out
}

// Media3, the Android TV app's player, stops at a decode time before zero:
// the AAC encoder's run-up had one in every film whose sound is converted.
func TestNothingIsDecodedBeforeZero(t *testing.T) {
	x264 := []string{"-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-g", "48", "-pix_fmt", "yuv420p"}
	mkv, _ := makeClip(t, "film.mkv", append(x264, "-c:a", "ac3")...)
	mp4, _ := makeClip(t, "film.mp4", append(x264, "-c:a", "aac")...)
	// The picture a frame after the sound: it is decoded from before zero.
	late := filepath.Join(t.TempDir(), "late.mp4")
	if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-itsoffset", "0.043", "-i", mp4, "-i", mp4,
		"-map", "0:v", "-map", "1:a", "-c", "copy", late).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	for _, r := range []Request{
		{File: mkv, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, Channels: 2}, Play: "a"},
		{File: mkv, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "b"},
		{File: mp4, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "c"},
		{File: late, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "d"},
	} {
		t.Run(r.Play, func(t *testing.T) { everySegment(t, r) })
	}
	seg, err := newEngine(t, 1).Segment(context.Background(),
		Request{File: mkv, Plan: plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2}, Play: "e"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range decodeTimes(t, seg) {
		if at < 0 {
			t.Errorf("a transcode has a decode time before zero: %d", at)
		}
	}
}

// x265's default is an open GOP: frames that follow a keyframe in the file
// are shown before it. ffmpeg's segment index gave those keyframes the
// wrong time (hlsArgs, skip_sidx).
func TestOpenGOPHEVCKeepsItsTimes(t *testing.T) {
	file, _ := makeClip(t, "film.mkv", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:keyint=48:open-gop=1",
		"-pix_fmt", "yuv420p", "-c:a", "aac")
	everySegment(t, Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "p"})
}

// An MP4 made from a Matroska file has its times rounded to the millisecond,
// so a keyframe can come a tick before the last frame's length says; ffmpeg
// then drops its presentation time (hlsArgs, setts).
func TestRoundedTimesKeepEverySegment(t *testing.T) {
	for _, codec := range [][]string{
		{"-c:v", "libx264", "-preset", "veryfast", "-g", "47"},
		{"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:keyint=47:open-gop=1", "-tag:v", "hvc1"},
	} {
		mkv, _ := makeClip(t, "film.mkv", append(codec, "-pix_fmt", "yuv420p", "-c:a", "aac")...)
		file := filepath.Join(filepath.Dir(mkv), "film.mp4")
		if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-i", mkv, "-c", "copy", file).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, out)
		}
		everySegment(t, Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "p"})
	}
}

// A TV recording or a Blu-ray's file: no index, and AAC with a header in
// every frame.
func TestTransportStreamPlays(t *testing.T) {
	file, p := makeClip(t, "film.ts", "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-output_ts_offset", "5000")
	if p.Container != "ts" {
		t.Fatalf("container %q", p.Container)
	}
	everySegment(t, Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true}, Play: "p"})
}

// HDR that names its transfer but not its colours.
func TestToneMapWithoutPrimaries(t *testing.T) {
	file, p := makeClip(t, "film.mkv", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:keyint=48:transfer=smpte2084",
		"-color_trc", "smpte2084", "-pix_fmt", "yuv420p10le", "-c:a", "aac")
	if v, _ := p.Video(); v.Transfer != "smpte2084" {
		t.Fatalf("transfer %q", v.Transfer)
	}
	e := newEngine(t, 1)
	if _, err := e.Segment(context.Background(), Request{File: file, Plan: plan.Plan{Mode: plan.Transcode, Audio: 1, AudioCopy: true, ToneMap: true}, Play: "p"}, 0); err != nil {
		t.Fatal(err)
	}
}

// Only an interlaced picture is put together from its halves.
func TestInterlacedIsDeinterlaced(t *testing.T) {
	_, p := makeClip(t, "dvd.mpg", "-vf", "interlace", "-c:v", "mpeg2video", "-flags", "+ilme+ildct", "-b:v", "2M", "-c:a", "mp2")
	v, _ := p.Video()
	if !v.Interlaced() {
		t.Fatalf("field order %q", v.FieldOrder)
	}
	pl := plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2}
	if f := videoFilter(v, pl, targetOf(pl), HW{Kind: "none"}); !strings.Contains(f, "bwdif") {
		t.Errorf("filter %s", f)
	}
	v.FieldOrder = "progressive"
	if f := videoFilter(v, pl, targetOf(pl), HW{Kind: "none"}); strings.Contains(f, "bwdif") {
		t.Errorf("filter %s", f)
	}
}
