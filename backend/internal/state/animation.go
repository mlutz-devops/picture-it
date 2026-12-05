package state

import (
	"sort"
	"time"
)

// Animation is immutable after Play. Ends are cumulative frame deadlines;
// Loops follows image/gif (-1: play once, 0: forever, positive: repeats).
type Animation struct {
	Frames   []Grid
	Ends     []time.Duration
	Duration time.Duration
	Loops    int
}

func (b *Board) cancelAnimation() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.animation = nil
}

func (b *Board) StopGIF() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.animation == nil {
		return
	}
	b.cancelAnimation()
	b.visible = b.saved.Manual
	b.broadcast()
}

func (b *Board) Play(a *Animation) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.saved
	next.Enabled = false
	if err := b.commit(next); err != nil {
		return err
	}
	b.cancelAnimation()
	b.animation = a
	b.visible = a.Frames[0]
	start := time.Now()
	b.broadcast()
	if len(a.Frames) == 1 {
		return nil
	}
	var advance func()
	advance = func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.animation != a {
			return
		}
		elapsed := time.Since(start)
		cycle := elapsed / a.Duration
		phase := elapsed % a.Duration
		if a.Loops != 0 && int64(cycle) > int64(max(0, a.Loops)) {
			b.visible = a.Frames[len(a.Frames)-1]
			b.broadcast()
			b.timer = nil
			return
		}
		i := sort.Search(len(a.Ends), func(i int) bool { return a.Ends[i] > phase })
		b.visible = a.Frames[i]
		b.encodeFrame()
		for peer := range b.peers {
			if len(peer) == 0 {
				b.enqueue(peer, b.frame)
			}
		} // Don't build a backlog of animation frames.
		deadline := start.Add(cycle*a.Duration + a.Ends[i])
		b.timer = time.AfterFunc(time.Until(deadline), advance)
	}
	b.timer = time.AfterFunc(time.Until(start.Add(a.Ends[0])), advance)
	return nil
}
