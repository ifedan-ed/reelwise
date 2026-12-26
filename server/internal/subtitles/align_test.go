package subtitles

import (
	"fmt"
	"strings"
	"testing"
)

// vtt makes a WebVTT file of n distinct lines, one every 4 s from start,
// each line's time scaled by rate (1: none) and moved by shift seconds.
func vtt(n int, start, shift, rate float64) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := range n {
		t := (start+float64(i)*4)*rate + shift
		b.WriteString(fmt.Sprintf("%s --> %s\nLine number %d of the film's dialogue\n\n", stamp(t), stamp(t+2), i))
	}
	return b.String()
}

func stamp(t float64) string {
	ms := int(t*1000 + 0.5)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func TestAlign(t *testing.T) {
	ref := vtt(300, 20, 0, 1)
	for _, c := range []struct {
		name  string
		sub   string
		ok    bool
		delay float64
	}{
		{"10.8 s early: shown 10.8 s later", vtt(300, 20, -10.8, 1), true, 10.8},
		{"half a second late", vtt(300, 20, 0.5, 1), true, -0.5},
		{"in step already", vtt(300, 20, 0.1, 1), false, 0},
		{"another frame rate drifts", vtt(300, 20, 0, 25.0/23.976), false, 0},
		{"too few lines in common", vtt(10, 20, -3, 1), false, 0},
		{"10 s late, its middle lines a second apart", uneven(300, 20, 10, 1.8), true, -10.9},
		{"a second late, its middle lines a second apart", uneven(300, 20, 1, 1.8), false, 0},
	} {
		a := Align(c.sub, ref)
		if a.OK != c.ok || a.Delay != c.delay {
			t.Errorf("%s: %+v, want ok %v delay %v", c.name, a, c.ok, c.delay)
		}
	}
	// SubRip timing (comma), tags and case are read the same.
	srt := strings.ReplaceAll(strings.ReplaceAll(vtt(300, 20, -2, 1), ".", ","), "Line number", "<i>LINE</i> number")
	if a := Align(srt, ref); !a.OK || a.Delay != 2 {
		t.Errorf("SubRip-style lines: %+v", a)
	}
}

// uneven is vtt with each line late by its own amount, from offset to
// offset+spread, as a subtitle timed by hand for another copy.
func uneven(n int, start, offset, spread float64) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := range n {
		t := start + float64(i)*4 + offset + spread*float64(i%10)/9
		b.WriteString(fmt.Sprintf("%s --> %s\nLine number %d of the film's dialogue\n\n", stamp(t), stamp(t+2), i))
	}
	return b.String()
}
