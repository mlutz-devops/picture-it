package test

import (
	"bytes"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"michaellutz.org/picture-it/internal/state"
)

func TestHybridPanelSkipsToLatestAndResyncs(t *testing.T) {
	var drawing, gif state.Grid
	drawing[31][63] = state.RGB{4, 5, 6}
	b := state.New(state.Saved{Manual: drawing}, nil, nil, time.Now())
	url := openServer(t, b) + "?format=rgb888-delta"
	connect := func() *websocket.Conn {
		t.Helper()
		p, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close() })
		return p
	}
	next := func(p *websocket.Conn) []byte {
		t.Helper()
		send(t, p, "next")
		p.SetReadDeadline(time.Now().Add(time.Second))
		kind, data, err := p.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			t.Fatalf("read panel packet: %v (%d)", err, kind)
		}
		return data
	}
	play := func() {
		t.Helper()
		if err := b.Play(&state.Animation{Frames: []state.Grid{gif}}); err != nil {
			t.Fatal(err)
		}
	}
	peer := connect()
	initial := next(peer)
	if len(initial) != 6145 || initial[0] != 0 || !bytes.Equal(initial[len(initial)-3:], []byte{4, 5, 6}) {
		t.Fatal("missing initial snapshot")
	}
	// Skip an unseen intermediate image. The frame must be relative to drawing.
	gif[0][1] = state.RGB{8, 8, 8}
	play()
	gif = state.Grid{}
	gif[0][0] = state.RGB{1, 2, 3}
	play()
	if got := next(peer); !bytes.Equal(got, []byte{1, 0, 0, 1, 2, 3, 7, 255, 0, 0, 0}) {
		t.Fatalf("wrong sparse patch %v", got)
	}
	for y := range gif {
		for x := range gif[y] {
			gif[y][x] = state.RGB{255, 255, 255}
		}
	}
	play()
	if got := next(peer); len(got) != 6145 || got[0] != 0 || got[6144] != 255 {
		t.Fatal("expected full frame for dense change")
	}
	b.StopGIF()
	if got := next(peer); !bytes.Equal(got, initial) {
		t.Fatal("wrong restored drawing")
	}
	if got := next(connect()); !bytes.Equal(got, initial) {
		t.Fatal("missing full snapshot on reconnect")
	}
}

func TestPanelGetsLatestDrawingAfterFallingBehind(t *testing.T) {
	var drawing, animation state.Grid
	drawing[1][0] = state.RGB{12, 34, 56}
	animation[0][0] = state.RGB{255, 0, 0}
	b := state.New(state.Saved{Manual: drawing}, nil, nil, time.Now())
	if err := b.Play(&state.Animation{Frames: []state.Grid{animation}}); err != nil {
		t.Fatal(err)
	}
	peer, _, err := websocket.DefaultDialer.Dial(openServer(t, b)+"?format=rgb888", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	readPixels := func() []byte {
		t.Helper()
		send(t, peer, "next")
		peer.SetReadDeadline(time.Now().Add(time.Second))
		kind, p, err := peer.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || len(p) != state.Width*state.Height*3 {
			t.Fatalf("invalid RGB frame: kind=%d bytes=%d err=%v", kind, len(p), err)
		}
		return p
	}
	if readPixels()[0] != 255 {
		t.Fatal("missing current GIF on connect")
	}
	for i := range 32 {
		animation[0][0][1] = byte(i)
		if err := b.Play(&state.Animation{Frames: []state.Grid{animation}}); err != nil {
			t.Fatal(err)
		}
	}
	b.StopGIF()
	want := make([]byte, state.Width*state.Height*3)
	copy(want[state.Width*3:], []byte{12, 34, 56})
	if !bytes.Equal(readPixels(), want) {
		t.Fatal("panel received a stale animation instead of drawing")
	}
}
