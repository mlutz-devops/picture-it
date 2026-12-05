package test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"michaellutz.org/picture-it/internal/state"
)

func TestUploadPlaybackWithoutBrowser(t *testing.T) {
	var drawing state.Grid
	drawing[1][2] = state.RGB{3, 4, 5}
	board := state.New(state.Saved{Manual: drawing}, nil, nil, time.Now())
	address := openServer(t, board)
	upload := func(data []byte, want int) {
		t.Helper()
		resp, err := http.Post("http"+strings.TrimSuffix(strings.TrimPrefix(address, "ws"), "/ws")+"/api/gif", "image/gif", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatal(resp.Status)
		}
	}
	pal := color.Palette{color.Black, color.White}
	black := image.NewPaletted(image.Rect(0, 0, 2, 1), pal)
	white := image.NewPaletted(black.Rect, pal)
	white.Pix = []byte{1, 1}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{black, white}, Delay: []int{2, 2}, LoopCount: -1}); err != nil {
		t.Fatal(err)
	}
	upload(buf.Bytes(), 204)
	upload([]byte("invalid"), 400)
	// No WebSocket subscribed during upload. A later client must see playback
	// and its final frame, not the saved drawing or an empty initial snapshot.
	peer, _, err := websocket.DefaultDialer.Dial(address, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	send(t, peer, `{"type":"get_grid"}`)
	for {
		f := read(t, peer, "color")
		grid, err := state.DecodeGrid(f.Grid)
		if err != nil || !f.GIF {
			t.Fatal("expected GIF snapshot", err)
		}
		if grid[0][0] == (state.RGB{255, 255, 255}) {
			break
		}
	}
	send(t, peer, `{"type":"gif_stop"}`)
	for {
		f := read(t, peer, "color")
		if f.GIF {
			continue
		}
		grid, err := state.DecodeGrid(f.Grid)
		if err != nil || grid != drawing {
			t.Fatal("drawing was not restored", err)
		}
		break
	}
	upload(buf.Bytes(), 204)
	send(t, peer, `{"type":"dw_toggle","enabled":true}`)
	for {
		f := read(t, peer, "color")
		if f.GIF {
			continue
		}
		if f.Enabled == nil || !*f.Enabled {
			t.Fatal("expected Date & Weather")
		}
		break
	}
}
