package engine

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/quality"
)

// HW is the hardware encoder a transcode uses (MEDIA_HWACCEL).
type HW struct {
	Kind   string // none, vaapi, qsv, nvenc
	Device string // the render node for vaapi and qsv (/dev/dri/renderD128)
}

// HWKinds are the values MEDIA_HWACCEL takes.
var HWKinds = []string{"none", "vaapi", "qsv", "nvenc"}

// Transcode settings. veryfast is the CPU preset that keeps a 1080p
// encode well ahead of playback on a few cores; CRF 23 is x264's own
// default quality. maxRate caps a burst so a home upload keeps up; a
// Quality preset lowers it to its own bitrate.
const (
	x264Preset = "veryfast"
	x264CRF    = "23"
	// x264Params lowers veryfast's subpixel motion search to whole pixels,
	// as Jellyfin does with the same preset (its x264opts subme=0; the
	// rest of its options are veryfast's own). Measured on the media
	// machine here, 30 s of 1080p HEVC to H.264: 15.1 s instead of 20.4 s
	// to encode (about a quarter faster), for 7% more bytes at the same
	// CRF. A conversion's first segment and every seek wait on the
	// encoder, and a film converted 1.9x faster than it plays instead of
	// 1.5x stays ahead with a second conversion running.
	x264Params = "subme=0"
	maxRate    = 10_000_000
	// maxWidth x maxHeight: a 4K source is scaled to fit 1080p when
	// transcoded. Encoding 4K on a CPU is several times slower than
	// playback.
	maxWidth, maxHeight = 1920, 1080
	// Uncapped AAC: stereo and 5.1.
	stereoRate, surroundRate = 160_000, quality.SurroundBitrate
)

// target is what a transcode makes: the picture's box and its bitrate
// ceiling, and the AAC sound's bitrates. Original's is the defaults above;
// a Quality preset's is its own row (plan.Parse took only a known id).
type target struct {
	boxW, boxH       int
	videoRate        int
	stereo, surround int
}

func targetOf(p plan.Plan) target {
	t := target{boxW: maxWidth, boxH: maxHeight, videoRate: maxRate, stereo: stereoRate, surround: surroundRate}
	if q, ok := quality.Lookup(p.Quality); ok && q.Capped() {
		t.boxW, t.boxH, t.videoRate, t.stereo = q.Width, q.Height, q.VideoBitrate, q.AudioBitrate
	}
	return t
}

// rate is a bitrate as ffmpeg writes it ("4000k").
func rate(bps int) string { return strconv.Itoa(bps/1000) + "k" }

// hlsArgs are ffmpeg's arguments for one HLS run of p, starting at
// segment start, which begins at second at, writing fragmented MP4 into
// dir.
//
// Timestamps: -ss seeks the input to the segment's start, and -copyts with
// -start_at_zero keeps the file's own timeline (starting at zero), so a run
// started at any segment lines up with the playlist and with segments of
// an earlier run.
//
// A transcode forces a keyframe every SegmentSeconds of output and lets
// the HLS muxer cut there, so every segment starts with one and is exactly
// that long. A remux can only cut at the file's own keyframes, and the
// muxer would choose them counting from wherever the run started, so it is
// told to cut at every keyframe instead, into pieces (p0.m4s, p1.m4s, ...),
// and the engine joins the pieces into the segments fixed for the file
// (keyframes.go, gatherLocked): every run then makes the same segments.
func hlsArgs(file string, pr *probe.Probe, p plan.Plan, start int, at float64, dir string, hw HW) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	transcode := p.Mode == plan.Transcode
	if transcode {
		args = append(args, hwInit(hw)...)
	} else {
		// Old containers (AVI) can lack timestamps a remux needs.
		args = append(args, "-fflags", "+genpts")
	}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', -1, 64))
	}
	args = append(args, "-copyts", "-start_at_zero", "-i", file)

	v, _ := pr.Video()
	t := targetOf(p)
	if transcode {
		args = append(args, "-filter_complex", videoFilter(v, p, t, hw)+"[v]", "-map", "[v]")
		args = append(args, videoEncoder(hw, t, p.Quality != "")...)
		// A keyframe at every segment boundary (t counts from the run's
		// start, which is itself on a boundary).
		args = append(args, "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", plan.SegmentSeconds))
	} else {
		args = append(args, "-map", "0:"+strconv.Itoa(v.Index), "-c:v", "copy")
		if v.Codec == "hevc" {
			// Browsers (and Apple's HLS) take HEVC in MP4 only as hvc1.
			args = append(args, "-tag:v", "hvc1")
		}
		// Each frame's length is the time to the next one. ffmpeg expects a
		// fragment to begin where the last frame's length ends, and one that
		// begins a tick earlier loses its presentation time (movenc.c,
		// check_pkt): in a file whose times are rounded (an MP4 made from a
		// Matroska file) some keyframes came out early and their segment was
		// never made.
		//
		// The first frames of a file with B-frames are decoded before zero,
		// which a fragment can't say and the Android TV app's player
		// (Media3) refuses: those few get one tick after another from zero
		// (N counts a run's frames). When they are shown does not change.
		// Only on a clock fine enough for a tick to be nothing.
		args = append(args, "-bsf:v", `setts=pts=PTS:dts=if(lt(DTS\,N)*lte(TB\,0.002)\,N\,DTS)`+
			`:duration=if(gte(NEXT_DTS\,DTS)\,NEXT_DTS-DTS\,DURATION)`)
	}

	var audioFilters []string
	if !transcode {
		// The AAC encoder's run-up (1024 samples of silence before zero) is
		// left out, for the same reason. A transcode needs neither: ffmpeg
		// moves its start to zero.
		audioFilters = append(audioFilters, `noise=drop=between(pts\,-8192\,-1)`)
	}
	if p.Audio >= 0 {
		args = append(args, "-map", "0:"+strconv.Itoa(p.Audio))
		if p.AudioCopy {
			args = append(args, "-c:a", "copy")
			if a, ok := pr.Stream(p.Audio); ok && a.Codec == "aac" && seeksByTime(pr.Container) {
				// AAC in a transport stream carries its header in every
				// frame (ADTS); MP4 wants it once, in the init segment.
				audioFilters = append(audioFilters, "aac_adtstoasc")
			}
		} else {
			bitrate := t.stereo
			if p.Channels >= 6 {
				bitrate = t.surround
			}
			args = append(args, "-c:a", "aac", "-ac", strconv.Itoa(p.Channels), "-b:a", rate(bitrate))
		}
		if len(audioFilters) > 0 {
			args = append(args, "-bsf:a", strings.Join(audioFilters, ","))
		}
	} else {
		args = append(args, "-an")
	}
	// The HLS muxer's cuts: a transcode's segments as they are; a remux's
	// pieces, one per keyframe (any keyframe after a millisecond is past
	// the next cut), numbered from 0 in each run.
	segTime, number, name := strconv.Itoa(plan.SegmentSeconds), strconv.Itoa(start), "%d.m4s"
	if !transcode {
		segTime, number, name = "0.001", "0", "p%d.m4s"
		// A B-frame stream can begin with a negative decode timestamp.
		// The HLS muxer would otherwise shift the entire first run to
		// make it nonnegative. A seek starts with positive timestamps
		// and gets no shift, making the two runs overlap at the join.
		args = append(args, "-avoid_negative_ts", "disabled")
	}
	segmentOptions := "movflags=+frag_discont+skip_sidx"
	if !transcode {
		// No edit list: a fragment's times are the file's own. With one,
		// ffmpeg moves the picture by how far the run's first keyframe is
		// shown after it is decoded and says so in the init segment; that
		// differs from keyframe to keyframe, and a player keeps the first
		// init segment it read, so after some seeks the picture was up to a
		// quarter of a second off the sound.
		// avoid_negative_ts again: without an edit list the segments' own
		// muxer would move every run to start at zero.
		segmentOptions += ":use_editlist=0:avoid_negative_ts=disabled"
	}
	args = append(args, "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1",
		// A sparse stream must not stall the muxer.
		"-max_muxing_queue_size", "4096",
		"-f", "hls", "-hls_time", segTime, "-hls_segment_type", "fmp4",
		// frag_discont: each fragment's decode time (tfdt) is the file's own
		// time. Without it a run started at a later segment writes its
		// fragments from zero and puts the start in the init segment's edit
		// list as an empty edit; Safari applies that edit on top of the
		// player's own placement, so a resume at 19:08 buffers from 38:10
		// and never starts. hls.js ignores the edit, which hid it in Chrome.
		//
		// skip_sidx: with a segment index (sidx), ffmpeg gives the first
		// frame of every fragment the time the last fragment ended at, not
		// its own (movenc.c, "the cts of the first sample must be the same
		// in all fragments"). In an open-GOP film (x265's default) the
		// keyframe is shown after frames that follow it in the file, so it
		// came out an eighth of a second early at every keyframe, and the
		// segments were counted one short: the last one never came. No
		// HLS player reads the sidx.
		"-hls_segment_options", segmentOptions,
		"-hls_fmp4_init_filename", "init.mp4", "-start_number", number,
		// A segment appears under its name only once it is complete.
		"-hls_flags", "temp_file+independent_segments", "-hls_list_size", "0",
		"-hls_segment_filename", dir+"/"+name, dir+"/ffmpeg.m3u8")
	return args
}

// videoFilter is the transcode's filter graph up to the encoder: the
// tone mapping, the size (fitted into t's box), and the
// pixel format the encoder takes (uploaded to the GPU for VAAPI and QSV).
func videoFilter(v probe.Stream, p plan.Plan, t target, hw HW) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[0:%d]null", v.Index)
	if v.Interlaced() {
		// DVDs and TV recordings: without this every movement is combed.
		// One frame out for each frame in, and only frames marked interlaced
		// are touched (a film on a TV channel is a mix).
		b.WriteString(",bwdif=mode=send_frame:deint=interlaced")
	}
	if p.ToneMap {
		// The colours are said outright: zscale refuses a file that names
		// its transfer (which is how it is known as HDR) but not its
		// primaries and matrix. HDR10 and HLG are always BT.2020.
		b.WriteString(",setparams=color_primaries=bt2020:colorspace=bt2020nc:color_trc=" + v.Transfer)
		// HDR (PQ or HLG) to SDR BT.709 with the Hable curve.
		b.WriteString(",zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0," +
			"zscale=t=bt709:m=bt709:r=tv")
	}
	// The size is worked out here rather than by ffmpeg's expressions, so
	// it is one exact number a test can read. scale keeps the picture's
	// shape on screen: it adjusts the sample aspect ratio to match.
	if w, h := quality.Fit(v.Width, v.Height, t.boxW, t.boxH); w != v.Width || h != v.Height {
		fmt.Fprintf(&b, ",scale=%d:%d", w, h)
	} else if v.Width <= 0 && v.Height > t.boxH {
		// ffprobe gave a height but no width: scale by the height alone.
		fmt.Fprintf(&b, ",scale=-2:%d", t.boxH)
	}
	switch hw.Kind {
	case "vaapi":
		b.WriteString(",format=nv12,hwupload")
	case "qsv":
		b.WriteString(",format=nv12,hwupload=extra_hw_frames=64")
	default:
		b.WriteString(",format=yuv420p")
	}
	return b.String()
}

// hwInit opens the hardware device before the input. The picture is
// decoded on the CPU and uploaded: slower than decoding on the GPU too, but
// it works with every filter (tone mapping, scaling) and every source.
func hwInit(hw HW) []string {
	switch hw.Kind {
	case "vaapi":
		return []string{"-init_hw_device", "vaapi=hw:" + hw.Device, "-filter_hw_device", "hw"}
	case "qsv":
		return []string{"-init_hw_device", "vaapi=va:" + hw.Device, "-init_hw_device", "qsv=hw@va", "-filter_hw_device", "hw"}
	}
	return nil
}

// videoEncoder is the encoder and its rate control. Each keeps a constant
// quality under t's ceiling (-maxrate, with a two-second buffer), so a
// quiet scene costs less than the cap. VAAPI and QSV run at a constant
// quality with no ceiling for Original, as before; a Quality preset
// (capped) needs one, so they switch to VBR at its bitrate there.
func videoEncoder(hw HW, t target, capped bool) []string {
	maxrate, bufsize := rate(t.videoRate), rate(2*t.videoRate)
	switch hw.Kind {
	case "vaapi":
		if capped {
			return []string{"-c:v", "h264_vaapi", "-rc_mode", "VBR", "-b:v", maxrate, "-maxrate", maxrate, "-bufsize", bufsize,
				"-profile:v", "high"}
		}
		return []string{"-c:v", "h264_vaapi", "-rc_mode", "CQP", "-qp", "23", "-profile:v", "high"}
	case "qsv":
		if capped {
			return []string{"-c:v", "h264_qsv", "-preset", "veryfast", "-b:v", maxrate, "-maxrate", maxrate, "-bufsize", bufsize,
				"-profile:v", "high"}
		}
		return []string{"-c:v", "h264_qsv", "-preset", "veryfast", "-global_quality", "23", "-profile:v", "high"}
	case "nvenc":
		return []string{"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-cq", "23", "-b:v", "0",
			"-maxrate", maxrate, "-bufsize", bufsize, "-profile:v", "high", "-forced-idr", "1"}
	}
	return []string{"-c:v", "libx264", "-preset", x264Preset, "-x264-params", x264Params, "-crf", x264CRF,
		"-maxrate", maxrate, "-bufsize", bufsize, "-profile:v", "high", "-sc_threshold", "0"}
}

// PlaylistOf is the HLS playlist of a file of duration seconds whose
// segments begin at starts: every segment listed from the start (a VOD
// playlist), so the player knows the length at once and can seek anywhere;
// a segment not made yet is made when it is asked for. Each segment's
// length is the stretch to the next start, rounded to the millisecond from
// the rounded starts, so the lengths add up to the starts exactly. The
// target duration is the longest segment, rounded up (a remux's segments
// run past plan.SegmentSeconds where the film has few keyframes).
func PlaylistOf(starts []float64, duration float64) []byte {
	ms := func(t float64) int64 { return int64(math.Round(t * 1000)) }
	lens := make([]int64, len(starts))
	longest := int64(plan.SegmentSeconds * 1000)
	for i, s := range starts {
		end := duration
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		lens[i] = ms(end) - ms(s)
		longest = max(longest, lens[i])
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-MAP:URI=\"hls/init.mp4\"\n", (longest+999)/1000)
	for i, l := range lens {
		fmt.Fprintf(&b, "#EXTINF:%d.%03d,\nhls/%d.m4s\n", l/1000, l%1000, i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return []byte(b.String())
}

// Segments is how many segments a file of duration seconds has.
func Segments(duration float64) int {
	n := int(duration) / plan.SegmentSeconds
	if float64(n*plan.SegmentSeconds) < duration-0.05 {
		n++
	}
	return max(n, 1)
}
