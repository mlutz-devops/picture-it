package state

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const Width, Height = 64, 32

type RGB [3]uint8
type Grid [Height][Width]RGB

// DecodeGrid rejects short arrays and null channels (encoding/json alone would
// silently zero-fill them when decoding into fixed arrays).
func DecodeGrid(data []byte) (Grid, error) {
	var grid Grid
	var rows [][][]*uint8
	if err := json.Unmarshal(data, &rows); err != nil {
		return grid, err
	}
	if len(rows) != Height {
		return grid, errors.New("invalid grid height")
	}
	for y, row := range rows {
		if len(row) != Width {
			return grid, errors.New("invalid grid width")
		}
		for x, pixel := range row {
			if len(pixel) != 3 || pixel[0] == nil || pixel[1] == nil || pixel[2] == nil {
				return grid, errors.New("invalid RGB pixel")
			}
			grid[y][x] = RGB{*pixel[0], *pixel[1], *pixel[2]}
		}
	}
	return grid, nil
}

type Pixel struct {
	X, Y int
	RGB  RGB
}

type Saved struct {
	Manual  Grid `json:"manual"`
	Enabled bool `json:"enabled"`
}

type Store interface {
	Save(context.Context, Saved) error
}

type Renderer func(time.Time) Grid

var (
	ErrMode    = errors.New("manual editing is disabled during display playback")
	ErrPatch   = errors.New("invalid pixel patch")
	ErrStorage = errors.New("could not save the board; reconnect to check its state")
)

type Board struct {
	mu        sync.Mutex
	store     Store
	render    Renderer
	saved     Saved
	visible   Grid
	frame     []byte
	peers     map[chan []byte]struct{}
	panels    map[chan []byte]struct{}
	closed    bool
	animation *Animation
	timer     *time.Timer
}

func New(saved Saved, store Store, render Renderer, now time.Time) *Board {
	b := &Board{saved: saved, store: store, render: render, peers: make(map[chan []byte]struct{})}
	b.updateFrame(now)
	b.encodeFrame()
	return b
}

func (b *Board) updateFrame(now time.Time) bool {
	grid := b.saved.Manual
	if b.saved.Enabled && b.render != nil {
		grid = b.render(now)
	}
	if b.frame != nil && b.visible == grid {
		return false
	}
	b.visible = grid
	return true
}

func (b *Board) encodeFrame() {
	b.frame, _ = json.Marshal(struct {
		Type    string `json:"type"`
		Grid    Grid   `json:"grid"`
		Enabled bool   `json:"enabled"`
		GIF     bool   `json:"gif,omitempty"`
	}{"color", b.visible, b.saved.Enabled, b.animation != nil})
	if len(b.panels) != 0 {
		pixels := b.rgbFrame()
		for panel := range b.panels {
			// Replace any frame the panel hasn't requested yet.
			select {
			case <-panel:
			default:
			}
			panel <- pixels
		}
	}
}

func (b *Board) rgbFrame() []byte {
	pixels := make([]byte, 0, Width*Height*3)
	for _, row := range b.visible {
		for _, rgb := range row {
			pixels = append(pixels, rgb[:]...)
		}
	}
	return pixels
}

func (b *Board) SubscribePanel() (<-chan []byte, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	panel := make(chan []byte, 1)
	if b.closed {
		close(panel)
		return panel, func() {}
	}
	if b.panels == nil {
		b.panels = make(map[chan []byte]struct{})
	}
	b.panels[panel] = struct{}{}
	panel <- b.rgbFrame()
	return panel, func() { b.mu.Lock(); defer b.mu.Unlock(); delete(b.panels, panel) }
}

func (b *Board) Subscribe() (reply func([]byte), unsubscribe func(), frames <-chan []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	peer := make(chan []byte, 16)
	if b.closed {
		close(peer)
		return func([]byte) {}, func() {}, peer
	}
	b.peers[peer] = struct{}{}
	return func(data []byte) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if data == nil { // get_grid: snapshot and enqueue under the same lock as broadcasts.
				data = b.frame
			}
			b.enqueue(peer, data)
		}, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.remove(peer)
		}, peer
}

func (b *Board) remove(peer chan []byte) {
	if _, ok := b.peers[peer]; ok {
		delete(b.peers, peer)
		close(peer)
	}
}

func (b *Board) enqueue(peer chan []byte, payload []byte) {
	if _, ok := b.peers[peer]; ok {
		select {
		case peer <- payload:
		default:
			b.remove(peer) // Slow peers must reconnect and request a fresh snapshot.
		}
	}
}

func (b *Board) broadcast() {
	b.encodeFrame()
	for peer := range b.peers {
		b.enqueue(peer, b.frame)
	}
}

func (b *Board) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.peers) + len(b.panels)
}

func (b *Board) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.cancelAnimation()
	for panel := range b.panels {
		close(panel)
		delete(b.panels, panel)
	}
	for peer := range b.peers {
		b.remove(peer)
	}
}

func (b *Board) Enabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.saved.Enabled
}

func (b *Board) Tick(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed && b.saved.Enabled && b.updateFrame(now) {
		b.broadcast()
	}
}

func (b *Board) commit(next Saved) error {
	if b.closed {
		return ErrStorage
	}
	if b.store != nil && next != b.saved {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := b.store.Save(ctx, next); err != nil {
			return errors.Join(ErrStorage, err)
		}
	}
	b.saved = next
	return nil
}

func (b *Board) SetMode(enabled bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.saved
	next.Enabled = enabled
	if err := b.commit(next); err != nil {
		return err
	}
	b.cancelAnimation()
	b.updateFrame(time.Now())
	b.broadcast()
	return nil
}

// Apply commits a whole stroke or clear as one ordered operation. Redis
// persistence and fanout are serialized with updates to the in-memory board.
func (b *Board) Apply(pixels []Pixel, clear bool) error {
	if !clear && (len(pixels) == 0 || len(pixels) > Width*Height) {
		return ErrPatch
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.saved.Enabled || b.animation != nil {
		return ErrMode
	}
	next := b.saved
	if clear {
		next.Manual = Grid{}
	}
	for _, p := range pixels {
		if p.X < 0 || p.X >= Width || p.Y < 0 || p.Y >= Height {
			return ErrPatch
		}
		next.Manual[p.Y][p.X] = p.RGB
	}
	if err := b.commit(next); err != nil {
		return err
	}
	b.visible = b.saved.Manual
	b.broadcast()
	return nil
}
