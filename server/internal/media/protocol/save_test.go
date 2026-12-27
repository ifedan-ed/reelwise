package protocol

import "testing"

// Every segment belongs to one part, the parts follow each other, and none
// is empty, however long the film is.
func TestSaveParts(t *testing.T) {
	for _, d := range []float64{0, 20, 299, 300, 599, 600, 601, 7200.5} {
		n, seen := SaveParts(d), map[int]bool{}
		last := 0
		for at := 0.0; at == 0 || at < d; at += 6 {
			p := SavePartOf(at, d)
			if p < last || p > last+1 || p >= n {
				t.Fatalf("%v s: second %v is in part %d of %d, after %d", d, at, p, n, last)
			}
			last, seen[p] = p, true
		}
		if len(seen) != n {
			t.Fatalf("%v s: %d parts of %d have something in them", d, len(seen), n)
		}
	}
	if n := SaveParts(3600); n != 12 {
		t.Fatalf("an hour in %d parts", n)
	}
}
