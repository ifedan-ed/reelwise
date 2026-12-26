package web

import "testing"

// Where a sign-in lands is never another host, as a browser reads it:
// browsers drop tabs and newlines and take a backslash for a slash.
func TestLocal(t *testing.T) {
	for in, want := range map[string]string{
		"": "/", "/": "/", "/title/movie/604?tab=cast#top": "/title/movie/604?tab=cast#top", "/search?q=am\u00e9lie": "/search?q=am\u00e9lie",
		"//evil.example": "/", `/\evil.example`: "/", "https://evil.example": "/", "evil.example": "/",
		"/\t/evil.example": "/", "/\n/evil.example": "/", "/\r\\evil.example": "/", "\t//evil.example": "/",
	} {
		if got := Local(in); got != want {
			t.Errorf("Local(%q) = %q, want %q", in, got, want)
		}
	}
}
