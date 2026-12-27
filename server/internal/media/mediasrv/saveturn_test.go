package mediasrv

import (
	"context"
	"errors"
	"testing"
	"time"
)

func still() error { return nil }

func (s *saveTurns) waitingFor(play string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.plays[play]; t != nil {
		return len(t.waiting)
	}
	return 0
}

func TestSaveTurnsGoInOrder(t *testing.T) {
	var s saveTurns
	ctx := context.Background()
	done, err := s.take(ctx, "a", 0, time.Minute, still)
	if err != nil {
		t.Fatal(err)
	}
	// Another film's part doesn't wait for this one's.
	other, err := s.take(ctx, "b", 5, time.Minute, still)
	if err != nil {
		t.Fatal(err)
	}
	other()
	got := make(chan int, 3)
	for i, n := range []int{3, 1, 2} {
		go func() {
			d, err := s.take(ctx, "a", n, time.Minute, still)
			if err != nil {
				t.Error(err)
				return
			}
			got <- n
			d()
		}()
		for s.waitingFor("a") <= i {
			time.Sleep(time.Millisecond)
		}
	}
	// One that is given up, or can't be written to, leaves the queue.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.take(gone, "a", 1, time.Minute, still); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	told, lost := 0, errors.New("the phone is gone")
	if _, err := s.take(ctx, "a", 1, time.Millisecond, func() error {
		if told++; told == 3 {
			return lost
		}
		return nil
	}); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	done()
	for _, want := range []int{1, 2, 3} {
		if n := <-got; n != want {
			t.Fatalf("part %d came when it was part %d's turn", n, want)
		}
	}
	for s.waitingFor("a") > 0 {
		time.Sleep(time.Millisecond)
	}
}
