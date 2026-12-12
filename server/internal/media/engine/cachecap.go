package engine

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The cache's size cap (Config.CacheMax, MEDIA_CACHE_MAX_GB). Segments
// are removed when a play ends and the extracted subtitles and fonts after
// cacheKeep unused (sweepCache), but long plays with many seeks, several
// at once, can still fill a disk. Every capEvery the folder is measured;
// over the cap, things go in this order until it is under:
//
//  1. segments more than keepBehind behind the last one each play asked
//     for (a jump back that far makes them again);
//  2. extracted subtitles and fonts, least recently used first, never
//     those an extraction is writing at that moment (Engine.hold);
//  3. whole plays, the longest untouched first; the play asked of last is
//     never ended this way.
//
// Keyframe lists (a few kilobytes each) are left: they are what makes a
// seek quick.
const (
	capEvery   = 30 * time.Second
	keepBehind = 120.0 // seconds of film behind the player
)

// keepUnderCap applies the cap once.
func (e *Engine) keepUnderCap() {
	if e.cfg.CacheMax <= 0 {
		return
	}
	used := dirSize(e.cfg.CacheDir)
	if used <= e.cfg.CacheMax {
		return
	}
	e.log.Warn("media: the cache is over its cap", "bytes", used, "cap", e.cfg.CacheMax)

	// 1. Segments far behind each player.
	for _, j := range e.jobsByTouch() {
		j.mu.Lock()
		used -= j.dropBehindLocked()
		j.mu.Unlock()
	}
	if used <= e.cfg.CacheMax {
		return
	}
	// 2. Extracted subtitles and fonts, oldest use first.
	type entry struct {
		path string
		at   time.Time
	}
	var olds []entry
	for _, d := range []string{subsDir, fontsDir} {
		root := filepath.Join(e.cfg.CacheDir, d)
		entries, _ := os.ReadDir(root)
		for _, en := range entries {
			if info, err := en.Info(); err == nil {
				olds = append(olds, entry{filepath.Join(root, en.Name()), info.ModTime()})
			}
		}
	}
	slices.SortFunc(olds, func(a, b entry) int { return a.at.Compare(b.at) })
	for _, o := range olds {
		if used <= e.cfg.CacheMax {
			return
		}
		// One an extraction is writing now is left (removeCached)
		used -= e.removeCached(o.path)
	}
	// 3. Whole plays, the longest untouched first, never the latest.
	jobs := e.jobsByTouch()
	for i := 0; i < len(jobs)-1 && used > e.cfg.CacheMax; i++ {
		j := jobs[i]
		size := dirSize(j.dir)
		e.mu.Lock()
		if e.jobs[j.key] == j {
			delete(e.jobs, j.key)
		}
		e.mu.Unlock()
		e.end(j)
		used -= size
		e.log.Warn("media: a play was ended for the cache cap", "play", j.play)
	}
}

// jobsByTouch is every job, the longest untouched first.
func (e *Engine) jobsByTouch() []*job {
	e.mu.Lock()
	all := make([]*job, 0, len(e.jobs))
	for _, j := range e.jobs {
		all = append(all, j)
	}
	e.mu.Unlock()
	touched := make(map[*job]time.Time, len(all))
	for _, j := range all {
		j.mu.Lock()
		touched[j] = j.touched
		j.mu.Unlock()
	}
	slices.SortFunc(all, func(a, b *job) int { return touched[a].Compare(touched[b]) })
	return all
}

// dropBehindLocked removes the job's segments more than keepBehind before
// the last one asked for, and says how many bytes went. j.mu is held.
func (j *job) dropBehindLocked() int64 {
	if j.last < 0 || len(j.starts) == 0 {
		return 0
	}
	cut := segmentAt(j.starts, j.starts[j.last]-keepBehind)
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return 0
	}
	var freed int64
	for _, en := range entries {
		name := en.Name()
		k, err := strconv.Atoi(strings.TrimSuffix(name, ".m4s"))
		if err != nil || !strings.HasSuffix(name, ".m4s") || k >= cut {
			continue
		}
		if info, err := en.Info(); err == nil && os.Remove(filepath.Join(j.dir, name)) == nil {
			freed += info.Size()
		}
	}
	return freed
}

// dirSize is the bytes of the regular files under root.
func dirSize(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
