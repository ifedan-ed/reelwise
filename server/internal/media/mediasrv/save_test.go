package mediasrv

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/protocol"
	"movienight/server/internal/ticket"
)

// long writes an 11-minute film: two parts of a saved copy.
func long(t *testing.T, path string) {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=10:duration=660",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=660", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-g", "40", "-c:a", "aac", "-b:a", "48k", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// The parts put together are the whole film as one MP4: every picture, in
// order, and no error in it, a part asked for again included.
func TestSavedPartsMakeOneFilm(t *testing.T) {
	f := newFixture(t, siteOrigin)
	film := filepath.Join(f.folder, "Films", "Long (2005).mkv")
	long(t, film)
	n := protocol.SaveParts(660)
	if n != 2 {
		t.Fatalf("%d parts", n)
	}
	for _, plan := range []string{remux, "a=1&ac=1&m=transcode"} {
		tk := f.api.Sign(ticket.Claims{Member: 1, Item: "lib-1", Source: "lib-1", Play: protocol.SavePlay + "x" + strconv.Itoa(len(plan)),
			File: film, Plan: plan})
		part := func(k int) string {
			resp, body := do(t, "GET", fmt.Sprintf("%s%s%s/save/%d.mp4", f.srv.URL, protocol.StreamPrefix, tk, k))
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "video/mp4" || resp.Header.Get("Cache-Control") != cacheNever {
				t.Fatalf("part %d: %d %v", k, resp.StatusCode, resp.Header)
			}
			return body
		}
		// All asked for at once, as an iPhone does, the later one first:
		// they are made in order, and a waiting one is answered already,
		// with an empty box to keep it alive.
		play := protocol.SavePlay + "x" + strconv.Itoa(len(plan))
		free, err := f.ms.saves.take(t.Context(), play, 0, time.Minute, still)
		if err != nil {
			t.Fatal(err)
		}
		first, second := make(chan string, 1), make(chan string, 1)
		go func() { second <- part(1) }()
		go func() { first <- part(0) }()
		for f.ms.saves.waitingFor(play) < 2 {
			time.Sleep(time.Millisecond)
		}
		free()
		one, two := <-first, <-second
		if !strings.HasPrefix(two, emptyBox) {
			t.Fatalf("part 1 didn't wait: %q", two[:16])
		}
		if plan == remux {
			one = part(0) // asked for again, made again: it still fits the next
		}
		if resp, _ := do(t, "GET", fmt.Sprintf("%s%s%s/save/2.mp4", f.srv.URL, protocol.StreamPrefix, tk)); resp.StatusCode != 404 {
			t.Fatalf("a part past the end: %d", resp.StatusCode)
		}
		joined := filepath.Join(t.TempDir(), "saved.mp4")
		if err := os.WriteFile(joined, []byte(one+two), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v", "-show_entries",
			"stream=nb_read_frames:format=duration", "-of", "json", joined).Output()
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Streams []struct {
				Frames string `json:"nb_read_frames"`
			} `json:"streams"`
			Format struct {
				Duration string `json:"duration"`
			} `json:"format"`
		}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		d, _ := strconv.ParseFloat(got.Format.Duration, 64)
		if got.Streams[0].Frames != "6600" || d < 659.5 || d > 660.5 {
			t.Fatalf("%s: the joined film has %s pictures in %s s", plan, got.Streams[0].Frames, got.Format.Duration)
		}
		if out, err := exec.Command("ffmpeg", "-v", "error", "-i", joined, "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
			t.Fatalf("%s: %v %.500s", plan, err, out)
		}
	}
}
