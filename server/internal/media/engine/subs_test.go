package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// The scanner lists a film's subtitles beside a trailer; they must open too.
func TestFindSidecarBesideATrailer(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Film.mkv", "Film-trailer.mkv", "English.srt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := findSidecar(filepath.Join(dir, "Film.mkv"), "English.srt"); !ok {
		t.Fatal("not found")
	}
}
