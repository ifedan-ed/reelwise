package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/plan"
)

// A first frame or a seek may take longer than IdleAfter. Only a play
// whose player has stopped asking is idle. Stop still wins immediately.
func TestWaitingForVideoIsNotIdle(t *testing.T) {
	for _, step := range []string{"init", "segment", "stop"} {
		t.Run(step, func(t *testing.T) {
			e := newEngine(t, 1)
			dir := t.TempDir()
			file := filepath.Join(dir, "source.mkv")
			mediatest.H264MKV(t, file)
			slow := filepath.Join(dir, "slow")
			if err := os.WriteFile(slow, []byte("#!/bin/sh\n: > \"$0.started\"\nwhile ! test -f \"$0.go\"; do sleep .02; done\nexec ffmpeg \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			e.cfg.FFmpeg = slow
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			req := Request{Play: step, File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, Channels: 2}}
			done := make(chan error, 1)
			go func() {
				var err error
				if step == "init" {
					_, err = e.Init(ctx, req)
				} else {
					_, err = e.Segment(ctx, req, 0)
				}
				done <- err
			}()
			for {
				if _, err := os.Stat(slow + ".started"); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("returned before ffmpeg began: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(10 * time.Millisecond):
				}
			}
			e.mu.Lock()
			j := e.jobs[jobKey(req.Play, req.Plan)]
			e.mu.Unlock()
			age := func() {
				j.mu.Lock()
				j.touched = time.Now().Add(-2 * e.cfg.IdleAfter)
				j.mu.Unlock()
			}
			if step == "stop" {
				if e.Stop(step) != 1 {
					t.Fatal("stop left the job running")
				}
				if err := <-done; err == nil {
					t.Fatal("stopped job returned a segment")
				}
				return
			}
			age()
			e.tend()
			if e.Status().Jobs != 1 {
				t.Fatal("deleted media with a player waiting for it")
			}
			if err := os.WriteFile(slow+".go", nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			e.tend()
			if e.Status().Jobs != 1 {
				t.Fatal("removed the result before the player could open it")
			}
			age()
			e.tend()
			if e.Status().Jobs != 0 {
				t.Fatal("unused media was kept after playback paused")
			}
		})
	}
}
