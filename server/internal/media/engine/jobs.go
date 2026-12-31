package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/protocol"
)

// How a job paces itself. The distances are in seconds of film and turned
// into segments here, so they stay the same whatever plan.SegmentSeconds
// is.
const (
	// lookahead: a segment this far past the last one made is waited for;
	// further is a seek, and the job restarts there. Waiting for the
	// running ffmpeg is quicker than starting another up to about this far.
	lookahead = 24 / plan.SegmentSeconds
	// pauseAhead and resumeAhead: ffmpeg is paused when it is this many
	// segments ahead of the last one the player asked for (ten minutes)
	// and carries on when the player is within resumeAhead of it (six
	// minutes). The player itself reads up to a few minutes ahead of what
	// it shows (player.js), so this keeps ffmpeg further ahead than that:
	// the player never waits on a segment, and a seek within the next ten
	// minutes finds its segment made. A paused film costs no CPU; its
	// segments on disk are the price (docs/limits.md).
	pauseAhead  = 600 / plan.SegmentSeconds
	resumeAhead = 360 / plan.SegmentSeconds
	// remuxPauseAhead and remuxResumeAhead are the same for a run that
	// copies the picture (a remux): two minutes ahead, carrying on within
	// one. Copying runs many times faster than the film plays, so it never
	// needs a long lead to keep the player fed, and a shorter one wastes
	// less reading and disk when the person seeks away.
	remuxPauseAhead  = 120 / plan.SegmentSeconds
	remuxResumeAhead = 60 / plan.SegmentSeconds
	// backfill: a remux run started for a seek begins this far before the
	// segment asked for (at the first segment there not already on disk),
	// so a jump back of ten seconds right after the seek finds its segment
	// made instead of restarting ffmpeg. Copying it costs a fraction of a
	// second; a transcode would pay the whole encode, so it starts at the
	// segment itself.
	backfill = 12.0
	// timeSeekBack: how far before its segment a remux run of a file with
	// no index starts (keyframes.go, seeksByTime): longer than keyframes
	// are apart in such files.
	timeSeekBack = 12.0
	// segmentWait is the longest a request waits for its segment (a slow
	// first transcode segment of a 4K file).
	segmentWait = 90 * time.Second
	// pollEvery is how often a waiting request looks for its segment: a
	// segment is served at most this long after ffmpeg finished it (a stat
	// each time, which costs nothing next to the wait itself).
	pollEvery = 20 * time.Millisecond
)

// job is one play's HLS: its folder and the ffmpeg run writing into it.
type job struct {
	key, play, file string
	plan            plan.Plan
	probe           *probe.Probe
	dir             string
	// starts is where each segment begins on the segments' clock, as the
	// playlist lists them: every plan.SegmentSeconds for a transcode, the file's
	// own keyframes for a remux (keyframes.go). firstKey is the remux's
	// first keyframe on that clock, where a run from the start begins.
	starts   []float64
	firstKey float64

	// users counts current requests, including those waiting for ffmpeg or
	// the job's lock. Engine.mu guards it together with the jobs map.
	users int

	// mu guards the fields below and every start and kill of a run, so two
	// requests for one play never start two ffmpegs. Engine.mu is never
	// waited for while holding it except briefly for counts and map updates.
	mu      sync.Mutex
	run     *run
	last    int // the last segment asked for
	made    int // the highest segment known to be complete in this run
	touched time.Time
	ended   bool // stopped; a request that still holds it starts nothing
	// gaps are a remux's segments that no run can make: the keyframe list
	// puts a keyframe where the file has none, so no piece starts there
	// and the picture of that stretch is in the segment before
	// (gatherLocked). Found once, every run cuts the file the same way, so
	// a request for one is answered as not found at once instead of
	// restarting ffmpeg, which could not make it either.
	gaps map[int]bool
	log  *slog.Logger // the engine's (nil in tests that make a job by hand)
}

// run is one ffmpeg process of a job.
type run struct {
	cmd       *exec.Cmd
	start     int // its first segment
	done      chan struct{}
	err       error       // set before done closes
	paused    bool        // stopped with SIGSTOP by the throttle
	killing   atomic.Bool // killed on purpose: its exit is no failure
	transcode bool        // holds one of Engine's transcode slots

	// A remux run writes a piece per keyframe (p0.m4s, p1.m4s, ...), which
	// gatherLocked joins into the segments the playlist lists. These are
	// its place in that: the next piece to look for, the segment being
	// gathered and its pieces so far, the init segment's tracks, and the
	// offset of this run's times from the keyframes' (measured on its
	// first piece: ffmpeg moves a run from the very start a few
	// milliseconds later, for the AAC encoder's priming).
	nextPiece  int
	gathering  int
	pieces     []string
	tracks     fragmentTracks
	offset     float64
	calibrated bool
}

// jobKey is a job's identity, and (hashed) its folder's name. The plan's
// key holds its Quality, so a play's 720p and 480p are two jobs with two
// folders: a segment made at one size is never served for the other.
func jobKey(play string, p plan.Plan) string { return play + "|" + p.Key() }

// Request names one HLS play: the file, the plan and the Movie Night play
// it belongs to (one job per play and plan).
type Request struct {
	File string
	Plan plan.Plan
	Play string
	// At is where the player is expected to start, in seconds (the resume
	// point; 0 for the beginning). Init starts the first run at the segment
	// holding it when no segment has been asked for yet.
	At float64
}

// Playlist is the play's HLS playlist.
func (e *Engine) Playlist(ctx context.Context, r Request) ([]byte, error) {
	p, starts, _, err := e.layout(ctx, r)
	if err != nil {
		return nil, err
	}
	return PlaylistOf(starts, p.Duration), nil
}

// layout is the file's probe and where its segments begin for r's plan
// (job.starts), with the first keyframe for a remux.
func (e *Engine) layout(ctx context.Context, r Request) (*probe.Probe, []float64, float64, error) {
	p, err := e.Probe(ctx, r.File)
	if err != nil {
		return nil, nil, 0, err
	}
	if r.Plan.Mode != plan.Remux {
		return p, gridStarts(p.Duration), 0, nil
	}
	kf, err := e.keyframes.get(ctx, r.File, p)
	if err != nil {
		return nil, nil, 0, err
	}
	return p, remuxStarts(kf, p.StartTime, p.Duration), kf[0] - p.StartTime, nil
}

// jobFor finds or makes the play's job, locked. After unlocking it,
// the caller must release the request with finishRequest.
func (e *Engine) jobFor(ctx context.Context, r Request) (*job, error) {
	p, starts, firstKey, err := e.layout(ctx, r)
	if err != nil {
		return nil, err
	}
	key := jobKey(r.Play, r.Plan)
	e.mu.Lock()
	j := e.jobs[key]
	if j == nil {
		// The folder: the key hashed, and a number of its own, so a play
		// that comes back while its ended job's folder is still being
		// removed (end runs after the job left the map) gets a new folder
		// that removal can't reach.
		sum := sha256.Sum256([]byte(key))
		e.jobSeq++
		j = &job{key: key, play: r.Play, file: r.File, plan: r.Plan, probe: p, starts: starts, firstKey: firstKey,
			dir: filepath.Join(e.cfg.CacheDir, jobsDir, hex.EncodeToString(sum[:12])+"-"+strconv.FormatUint(e.jobSeq, 10)), made: -1, last: -1,
			log: e.log}
		e.jobs[key] = j
	}
	j.users++
	e.mu.Unlock()
	j.mu.Lock()
	j.touched = time.Now()
	return j, nil
}

// Only start the idle clock once the player has its answer. A slow
// first frame or a seek can otherwise lose its folder mid-request.
func (e *Engine) finishRequest(j *job) {
	j.mu.Lock()
	j.touched = time.Now()
	e.mu.Lock()
	j.users--
	e.mu.Unlock()
	j.mu.Unlock()
}

// Init is the path of the play's fMP4 init segment, starting the job when
// it has not run yet.
func (e *Engine) Init(ctx context.Context, r Request) (string, error) {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return "", err
	}
	defer e.finishRequest(j)
	path := filepath.Join(j.dir, "init.mp4")
	if j.run == nil || (closed(j.run.done) && !exists(path)) {
		// No segment asked for yet: the run starts where the player is
		// expected to start (r.At, the resume point Movie Night put in the
		// ticket), so a resumed play converts from there at once instead
		// of from 0:00 first. The first segment asked for restarts it
		// elsewhere when it is far off (Start over). Segments are the same
		// whichever run makes them.
		first := j.last
		if first < 0 {
			first = segmentAt(j.starts, r.At)
		}
		if err := e.start(j, first); err != nil {
			e.forgetIdle(j)
			j.mu.Unlock()
			return "", err
		}
	}
	j.mu.Unlock()
	// ffmpeg creates init.mp4 at once but fills it in only as the first
	// segment is finished: the init is complete once that segment is. The
	// player asks for the init and its first segment together, so a seek
	// may restart ffmpeg meanwhile; then the new run's init is waited for.
	for range 4 {
		j.mu.Lock()
		rn := j.run
		resume(rn) // the player is here: a paused run goes on
		j.mu.Unlock()
		first := filepath.Join(j.dir, strconv.Itoa(rn.start)+".m4s")
		_, err := e.wait(ctx, j, rn, first, -1)
		if err == nil {
			return e.wait(ctx, j, rn, path, -1)
		}
		j.mu.Lock()
		replaced := j.run != rn
		j.mu.Unlock()
		if !replaced {
			return "", err
		}
	}
	return "", errors.New("the play kept moving")
}

// Prepare starts the play's job ahead of the player, where it is expected
// to start (r.At), and returns without waiting for a segment. The API
// calls it the moment it answers a watch request, so ffmpeg is already
// making the first segment while the page builds the player, loads hls.js
// and reads the playlist (on the web player, about a third of a second
// of the start). The probe and a remux's keyframes are read here too, so
// the playlist that follows finds them kept.
//
// A job that already has a run is left alone (the player came first, or
// the play was prepared twice); one the player never asks of ends after
// IdleAfter, as any other. ErrBusy when a transcode has no free slot: the
// player's own requests then answer the same.
func (e *Engine) Prepare(ctx context.Context, r Request) error {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return err
	}
	defer e.finishRequest(j)
	defer j.mu.Unlock()
	if j.run != nil {
		return nil
	}
	if err := e.start(j, segmentAt(j.starts, r.At)); err != nil {
		e.forgetIdle(j)
		return err
	}
	return nil
}

// Segment is the path of segment n of the play, made when needed: waited
// for when the running ffmpeg is about to write it, otherwise ffmpeg is
// (re)started at n.
func (e *Engine) Segment(ctx context.Context, r Request, n int) (string, error) {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return "", err
	}
	defer e.finishRequest(j)
	if n < 0 || n >= len(j.starts) {
		j.mu.Unlock()
		return "", ErrNotFound
	}
	j.last = n
	if j.gaps[n] {
		j.mu.Unlock()
		return "", ErrNotFound
	}
	path := filepath.Join(j.dir, strconv.Itoa(n)+".m4s")
	// A segment on disk is served whichever run made it: every run cuts
	// the film at the same places (keyframes.go), so it is the same film
	// with the same times.
	//
	// made is counted before looking: a segment finished between the two
	// would otherwise pass for one made and removed, and restart ffmpeg.
	made := j.madeLocked()
	if exists(path) {
		j.mu.Unlock()
		return path, nil
	}
	rn := j.run
	running := rn != nil && !closed(rn.done)
	// n <= made and not on disk: made by this run and removed since (the
	// cache cap, cachecap.go); only a new run makes it again.
	if !running || n < rn.start || n <= made || n > made+e.lookahead {
		if err := e.start(j, n); err != nil {
			e.forgetIdle(j)
			j.mu.Unlock()
			return "", err
		}
		rn = j.run
	} else if rn.paused {
		resume(rn)
	}
	j.mu.Unlock()
	return e.wait(ctx, j, rn, path, n)
}

// SavePart is the first and last segment of part n of a converted copy
// (protocol.SaveParts).
func (e *Engine) SavePart(ctx context.Context, r Request, n int) (first, last int, err error) {
	p, starts, _, err := e.layout(ctx, r)
	if err != nil {
		return 0, 0, err
	}
	first = -1
	for k, t := range starts {
		if protocol.SavePartOf(t, p.Duration) == n {
			if first < 0 {
				first = k
			}
			last = k
		}
	}
	if first < 0 {
		return 0, 0, ErrNotFound
	}
	return first, last, nil
}

// Gap says whether segment n of the play is one no run can make (job.gaps).
func (e *Engine) Gap(r Request, n int) bool {
	e.mu.Lock()
	j := e.jobs[jobKey(r.Play, r.Plan)]
	e.mu.Unlock()
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.gaps[n]
}

// wait waits for path to appear while rn runs. path is segment n's, or
// with n < 0 another file (the init segment); a segment found meanwhile to
// be a gap (job.gaps) is not found at once.
func (e *Engine) wait(ctx context.Context, j *job, rn *run, path string, n int) (string, error) {
	deadline := time.NewTimer(segmentWait)
	defer deadline.Stop()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		if exists(path) {
			return path, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", fmt.Errorf("ffmpeg made nothing in %s", segmentWait)
		case <-rn.done:
			j.mu.Lock()
			if j.run == rn {
				// The last pieces of a run that reached the end.
				j.gatherLocked()
			}
			j.mu.Unlock()
			if exists(path) {
				return path, nil
			}
			if rn.err != nil {
				return "", rn.err
			}
			// ffmpeg finished without it: past the end, or the run was
			// replaced by a seek elsewhere.
			j.mu.Lock()
			replaced := j.run != rn
			j.mu.Unlock()
			if replaced {
				return "", errors.New("the play moved elsewhere")
			}
			return "", ErrNotFound
		case <-tick.C:
			j.mu.Lock()
			if j.run == rn {
				j.gatherLocked()
			}
			gap := n >= 0 && j.gaps[n]
			j.mu.Unlock()
			if gap {
				return "", ErrNotFound
			}
		}
	}
}

// madeLocked is the highest complete segment of the job's current run,
// found by looking for the next ones on disk (segments appear in order).
// A remux's are joined from the run's pieces first.
func (j *job) madeLocked() int {
	if j.run == nil {
		return -1
	}
	if j.plan.Mode == plan.Remux {
		j.gatherLocked()
		return j.made
	}
	if j.made < j.run.start-1 {
		j.made = j.run.start - 1
	}
	for exists(filepath.Join(j.dir, strconv.Itoa(j.made+1)+".m4s")) {
		j.made++
	}
	return j.made
}

// start replaces the job's ffmpeg with one for segment n: a transcode
// starts at n, a remux up to backfill seconds before it (backfillFrom).
// The replaced run's segments are deleted, except those just before n,
// which a jump back still wants. j.mu is held.
func (e *Engine) start(j *job, n int) error {
	if j.ended {
		return ErrNotFound
	}
	if old := j.run; old != nil {
		made := j.madeLocked() // the last pieces it finished count as its segments
		kill(old)
		j.dropSegmentsLocked(old.start, made, n)
	}
	if j.plan.Mode == plan.Remux {
		n = j.backfillFrom(n)
	}
	transcode := j.plan.Mode == plan.Transcode
	if transcode {
		e.mu.Lock()
		slots := e.cfg.MaxTranscodes
		if strings.HasPrefix(j.play, protocol.SavePlay) && slots > 1 {
			slots-- // a copy being saved leaves one for somebody watching
		}
		full := e.transcodes >= slots
		if !full {
			e.transcodes++
		}
		e.mu.Unlock()
		if full {
			return ErrBusy
		}
	}
	release := func() {
		if transcode {
			e.mu.Lock()
			e.transcodes--
			e.mu.Unlock()
		}
	}
	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		release()
		return err
	}
	// Every run writes the init segment again; one from a run killed half
	// way must not be served meanwhile. A killed remux run's pieces go too:
	// the next run numbers its own from 0.
	_ = os.Remove(filepath.Join(j.dir, "init.mp4"))
	if old, _ := filepath.Glob(filepath.Join(j.dir, "p*.m4s*")); len(old) > 0 {
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	// Where the run starts: a transcode at the segment's grid mark;
	// a remux at the segment's keyframe. ffmpeg's -ss counts from the
	// file's start time, as the segments' clock does, and seeks to the
	// keyframe at or before it: a millisecond past the keyframe lands on
	// it whatever the rounding.
	at := j.starts[n]
	if j.plan.Mode == plan.Remux && n > 0 {
		at += 0.001
		if seeksByTime(j.probe.Container) {
			// No index: a seek lands on any frame, and ffmpeg drops what
			// comes before the next keyframe, which would be past this one.
			// It starts well before instead; the pieces before the segment
			// are dropped (gatherLocked).
			at = max(0, at-timeSeekBack)
		}
	}
	cmd := exec.Command(e.cfg.FFmpeg, hlsArgs(j.file, j.probe, j.plan, n, at, j.dir, e.cfg.HW)...)
	tail := &tailBuffer{max: 4096}
	cmd.Stderr = tail
	// Its own process group, so a kill or a pause reaches ffmpeg alone.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		release()
		return fmt.Errorf("ffmpeg didn't start: %w", err)
	}
	rn := &run{cmd: cmd, start: n, done: make(chan struct{}), transcode: transcode, gathering: n}
	j.run, j.made = rn, n-1
	e.log.Info("media: ffmpeg started", "play", j.play, "mode", string(j.plan.Mode), "quality", j.plan.Quality, "segment", n)
	go func() {
		err := cmd.Wait()
		release()
		if err != nil && !rn.killing.Load() {
			msg := strings.TrimSpace(tail.String())
			if msg == "" {
				msg = err.Error()
			}
			rn.err = &probe.ToolError{Tool: "ffmpeg", Msg: "ffmpeg failed: " + msg}
			e.log.Warn("media: ffmpeg failed", "play", j.play, "mode", string(j.plan.Mode), "err", msg)
		}
		close(rn.done)
	}()
	return nil
}

// backfillFrom is where a remux run for segment n starts: the first of
// the segments in the backfill seconds before n that are not on disk, so
// they are made with it (none made: n itself).
func (j *job) backfillFrom(n int) int {
	lo := segmentAt(j.starts, j.starts[n]-backfill)
	from := n
	for from > lo && !exists(j.segmentPath(from-1)) {
		from--
	}
	return from
}

// dropSegmentsLocked deletes the segments first..last of a run a seek
// replaced, except the backfill seconds before segment keep (the new
// run's target), so the folder holds what is near the player and not
// every stretch the person ever seeked through. j.mu is held.
func (j *job) dropSegmentsLocked(first, last, keep int) {
	keepFrom := segmentAt(j.starts, j.starts[keep]-backfill)
	for k := first; k <= last; k++ {
		if k >= keepFrom && k < keep {
			continue
		}
		_ = os.Remove(j.segmentPath(k))
	}
}

// segmentPath is where segment k is kept.
func (j *job) segmentPath(k int) string { return filepath.Join(j.dir, strconv.Itoa(k)+".m4s") }

// gatherLocked joins the current remux run's finished pieces into
// segments, and counts them in j.made. A piece belongs to the segment whose
// start it is at or past (j.starts); a segment is finished when a piece of
// the next one appears, or the run ended at the end of the film. Pieces
// before the run's first segment (none, unless the seek fell short) are
// dropped. j.mu is held.
func (j *job) gatherLocked() {
	rn := j.run
	if rn == nil || j.plan.Mode != plan.Remux {
		return
	}
	// tol: how far a piece's time may be from its keyframe's, after the
	// offset (the two clocks' rounding: Matroska counts milliseconds).
	const tol = 0.005
	for {
		p := filepath.Join(j.dir, "p"+strconv.Itoa(rn.nextPiece)+".m4s")
		if !exists(p) {
			break
		}
		if rn.tracks == nil {
			// The init segment is complete once the first piece is.
			tr, err := readTracks(filepath.Join(j.dir, "init.mp4"))
			if err != nil {
				return
			}
			rn.tracks = tr
		}
		t, err := pieceStart(p, rn.tracks)
		if err != nil {
			return
		}
		if !rn.calibrated {
			want := j.starts[rn.start]
			if rn.start == 0 {
				want = j.firstKey
			}
			if d := t - want; d > -0.25 && d < 0.25 {
				rn.offset = d
			}
			rn.calibrated = true
		}
		k := segmentOf(j.starts, t-rn.offset, tol)
		rn.nextPiece++
		if k < rn.gathering {
			_ = os.Remove(p)
			continue
		}
		for k > rn.gathering {
			// The piece begins a later segment: the one gathered is done.
			if !j.finishLocked() {
				// No piece of its own (the keyframe list and the file
				// disagree): no run can make it (job.gaps).
				j.gapLocked(rn.gathering)
				rn.gathering++
			}
		}
		rn.pieces = append(rn.pieces, p)
	}
	if closed(rn.done) && rn.err == nil && !rn.killing.Load() && len(rn.pieces) > 0 {
		// ffmpeg reached the end: what is left is the last segment.
		j.finishLocked()
	}
}

// gapLocked notes segment n as one no run can make (job.gaps), once.
// j.mu is held.
func (j *job) gapLocked(n int) {
	if j.gaps[n] {
		return
	}
	if j.gaps == nil {
		j.gaps = map[int]bool{}
	}
	j.gaps[n] = true
	if j.log != nil {
		j.log.Warn("media: the keyframe list puts a segment where the file has no keyframe; it is answered as not found",
			"play", j.play, "segment", n)
	}
}

// finishLocked writes the segment being gathered from its pieces and moves
// on to the next. false: it had no pieces. j.mu is held.
func (j *job) finishLocked() bool {
	rn := j.run
	n := rn.gathering
	if len(rn.pieces) == 0 {
		return false
	}
	if err := joinPieces(filepath.Join(j.dir, strconv.Itoa(n)+".m4s"), rn.pieces); err != nil {
		return false
	}
	for _, p := range rn.pieces {
		_ = os.Remove(p)
	}
	rn.pieces = nil
	rn.gathering = n + 1
	j.made = n
	return true
}

// forgetIdle drops a job left with no ffmpeg running (its start was
// refused as busy) and its folder, so it is not counted as a play. j.mu is
// held.
func (e *Engine) forgetIdle(j *job) {
	if j.run != nil && !closed(j.run.done) {
		return
	}
	e.mu.Lock()
	if e.jobs[j.key] == j {
		delete(e.jobs, j.key)
	}
	e.mu.Unlock()
	j.ended = true
	_ = os.RemoveAll(j.dir)
}

// kill kills a run and waits for it to be gone, so its last writes cannot
// land in the folder after the next run started. The owning job's mu is
// held.
func kill(rn *run) {
	if closed(rn.done) {
		return
	}
	rn.killing.Store(true)
	// SIGKILL reaches a paused process too.
	_ = syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGKILL)
	<-rn.done
}

func resume(rn *run) {
	if rn.paused && !closed(rn.done) {
		_ = syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGCONT)
		rn.paused = false
	}
}

// Stop ends every job of a play (the API says the play stopped, or moved
// to another audio track) and removes its folder.
func (e *Engine) Stop(play string) int {
	e.mu.Lock()
	var gone []*job
	for k, j := range e.jobs {
		if j.play == play {
			gone = append(gone, j)
			delete(e.jobs, k)
		}
	}
	e.mu.Unlock()
	for _, j := range gone {
		e.end(j)
	}
	return len(gone)
}

// end kills a job's run and removes its folder; the job is already out of
// the map.
func (e *Engine) end(j *job) {
	j.mu.Lock()
	j.ended = true
	if j.run != nil {
		kill(j.run)
	}
	j.mu.Unlock()
	_ = os.RemoveAll(j.dir)
	e.log.Info("media: play ended", "play", j.play, "mode", string(j.plan.Mode))
}

// tend runs every second: idle jobs end, and a run far ahead of its
// player pauses until the player catches up.
func (e *Engine) tend() {
	now := time.Now()
	e.mu.Lock()
	all := make([]*job, 0, len(e.jobs))
	for _, j := range e.jobs {
		all = append(all, j)
	}
	e.mu.Unlock()
	for _, j := range all {
		j.mu.Lock()
		idle := now.Sub(j.touched) > e.cfg.IdleAfter
		if idle {
			// A new request may already have the job while waiting for
			// j.mu. Check and retire it under the same lock as jobFor.
			e.mu.Lock()
			idle = e.jobs[j.key] == j && j.users == 0
			if idle {
				delete(e.jobs, j.key)
			}
			e.mu.Unlock()
		}
		if rn := j.run; !idle && rn != nil && !closed(rn.done) {
			// Ahead of the last segment asked for, or of the run's own
			// start while nothing of it has been asked yet (a run Prepare
			// or Init started, the player still loading): measured from
			// -1, such a run far into the film was paused before it made
			// its first segment, and the player waited on it for good.
			switch pace(rn.paused, j.madeLocked()-max(j.last, rn.start), j.plan.Mode == plan.Remux) {
			case pauseRun:
				if syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGSTOP) == nil {
					rn.paused = true
				}
			case resumeRun:
				resume(rn)
			}
		}
		j.mu.Unlock()
		if idle {
			e.end(j)
		}
	}
}

// What tend does with a running ffmpeg.
type paceAction int

const (
	keepRun paceAction = iota
	pauseRun
	resumeRun
)

// pace decides from how many segments the run is ahead of the player's
// last request; remux runs keep a shorter lead (remuxPauseAhead). The gap
// between the pause and resume marks keeps it from stopping and starting
// ffmpeg every second around one line.
func pace(paused bool, ahead int, remux bool) paceAction {
	stopAt, goOn := pauseAhead, resumeAhead
	if remux {
		stopAt, goOn = remuxPauseAhead, remuxResumeAhead
	}
	switch {
	case !paused && ahead >= stopAt:
		return pauseRun
	case paused && ahead < goOn:
		return resumeRun
	}
	return keepRun
}

func exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func closed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// tailBuffer keeps the last max bytes written (ffmpeg's messages).
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b.Write(p)
	if over := t.b.Len() - t.max; over > 0 {
		t.b.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}

// segmentAt is the index of the segment holding second t: the last whose
// start is at or before t (0 for t at or before the first, or no segments).
func segmentAt(starts []float64, t float64) int {
	n := 0
	for i, s := range starts {
		if s > t {
			break
		}
		n = i
	}
	return n
}
