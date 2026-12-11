package engine

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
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
