package mediasrv

import (
	"context"
	"sync"
	"time"
)

// saveAlive is how often a waiting part's answer gets an empty box, so no
// proxy or phone gives it up as dead: a long film's last part waits for
// all of it.
const saveAlive = 30 * time.Second

// emptyBox is an MP4 "free" box: players skip it between fragments.
const emptyBox = "\x00\x00\x00\x08free"

// saveTurns lets the parts of one save be asked for together, as an iPhone
// does (iOS holds back downloads an app starts one by one in the
// background). One ffmpeg makes the film from front to back, so they are
// answered one at a time, the lowest waiting part first.
type saveTurns struct {
	mu    sync.Mutex
	plays map[string]*saveTurn
}

type saveTurn struct {
	busy    bool
	waiting map[chan struct{}]int // closed when its turn has come; its part
}

// take waits for part n's turn, calling alive at once and then every so
// often while it waits; done ends the turn.
func (s *saveTurns) take(ctx context.Context, play string, n int, every time.Duration, alive func() error) (done func(), err error) {
	s.mu.Lock()
	if s.plays == nil {
		s.plays = map[string]*saveTurn{}
	}
	t := s.plays[play]
	if t == nil {
		t = &saveTurn{waiting: map[chan struct{}]int{}}
		s.plays[play] = t
	}
	done = func() { s.next(play, t) }
	if !t.busy {
		t.busy = true
		s.mu.Unlock()
		return done, nil
	}
	turn := make(chan struct{})
	t.waiting[turn] = n
	s.mu.Unlock()

	tick := time.NewTicker(every)
	defer tick.Stop()
	for err = alive(); err == nil; {
		select {
		case <-turn:
			return done, nil
		case <-ctx.Done():
			err = ctx.Err()
		case <-tick.C:
			err = alive()
		}
	}
	s.mu.Lock()
	_, still := t.waiting[turn]
	delete(t.waiting, turn)
	s.mu.Unlock()
	if !still { // its turn came just now: the next one's
		done()
	}
	return nil, err
}

func (s *saveTurns) next(play string, t *saveTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first chan struct{}
	for c, n := range t.waiting {
		if first == nil || n < t.waiting[first] {
			first = c
		}
	}
	if first == nil {
		delete(s.plays, play)
		return
	}
	delete(t.waiting, first)
	close(first)
}
