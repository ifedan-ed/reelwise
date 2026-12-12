package engine

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/probe"
)

// Over the cap, segments far behind the player go first, then the
// least recently used subtitles; under it nothing is touched.
func TestCacheCap(t *testing.T) {
	// The engine without its housekeeping, which would read the cap while
	// the test changes it.
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &Engine{cfg: Config{CacheDir: t.TempDir(), Log: quiet}, log: quiet, jobs: map[string]*job{}}
	j := &job{key: "k", play: "p", dir: filepath.Join(e.cfg.CacheDir, jobsDir, "j1"), starts: gridStarts(400), last: 100,
		made: -1, touched: time.Now()}
	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for k := 0; k <= 100; k++ {
		if err := os.WriteFile(j.segmentPath(k), make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.mu.Lock()
	e.jobs[j.key] = j
	e.mu.Unlock()
	sub := func(name string, age time.Duration) string {
		d := filepath.Join(e.cfg.CacheDir, subsDir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "3.vtt"), make([]byte, 2000), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		_ = os.Chtimes(d, at, at)
		return d
	}
	old, recent := sub("old", time.Hour), sub("recent", time.Minute)

	// 10,100 bytes of segments and 4,000 of subtitles: under 20,000 nothing goes.
	e.cfg.CacheMax = 20_000
	e.keepUnderCap()
	if !exists(j.segmentPath(0)) || !exists(filepath.Join(old, "3.vtt")) {
		t.Fatal("removed under the cap")
	}
	// Over 8,200: the segments before 80 s (two minutes behind segment
	// 100, at 200 s) go, 4,000 bytes, which is not enough; then the older
	// subtitle.
	e.cfg.CacheMax = 8_200
	e.keepUnderCap()
	if exists(j.segmentPath(39)) || !exists(j.segmentPath(40)) || !exists(j.segmentPath(100)) {
		t.Fatal("segments behind the player kept, or the ones near it removed")
	}
	if exists(filepath.Join(old, "3.vtt")) || !exists(filepath.Join(recent, "3.vtt")) {
		t.Fatal("the subtitles were not removed oldest first")
	}
	if e.Status().Jobs != 1 {
		t.Fatal("the only play was ended")
	}
}

// The cap never removes subtitles while they are being extracted: an
// extraction running when the folder is over the cap still ends with its
// files in place. Before 2026-12-12 the cap took the extraction's
// temporary folder from under ffmpeg, and the subtitle failed.
func TestCapLeavesAnExtractionAlone(t *testing.T) {
	mediatest.FFmpeg(t)
	// A stand-in for ffmpeg that writes the files it is asked for, then
	// waits to be let go: the cap runs while it waits.
	bin := t.TempDir()
	release := filepath.Join(bin, "release")
	started := filepath.Join(bin, "started")
	fake := filepath.Join(bin, "ffmpeg")
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in *.vtt) printf 'WEBVTT\\n\\n00:00.000 --> 00:01.000\\nHello\\n' > \"$a\";; *.ass) printf '[Script Info]\\n' > \"$a\";; esac; done\n" +
		": > " + started + "\nwhile [ ! -e " + release + " ]; do sleep 0.02; done\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// CacheMax: a byte, so always over the cap
	e, err := New(Config{Prober: probe.Runner{}, CacheDir: t.TempDir(), FFmpeg: fake, MaxTranscodes: 1, CacheMax: 1,
		HW: HW{Kind: "none"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	file := filepath.Join(t.TempDir(), "Film.mkv")
	mediatest.HEVCWithTracks(t, file)

	done := make(chan error, 1)
	var path string
	go func() {
		var err error
		path, err = e.Subtitle(context.Background(), file, mediatest.HEVCSubSRT, "vtt")
		done <- err
	}()
	for !exists(started) {
		time.Sleep(10 * time.Millisecond)
	}
	// Over the cap while the files are written
	e.keepUnderCap()
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the extraction failed: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(b), "WEBVTT") {
		t.Fatalf("the subtitle: %q %v", b, err)
	}
	// Done and unused: the cap may take it now
	e.keepUnderCap()
	if exists(path) {
		t.Fatal("the cap left extracted subtitles over the cap")
	}
}
