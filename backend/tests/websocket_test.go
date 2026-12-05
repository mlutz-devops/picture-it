package test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"michaellutz.org/picture-it/internal/config"
	"michaellutz.org/picture-it/internal/server"
	"michaellutz.org/picture-it/internal/state"
)

type boardFrame struct {
	GIF     bool            `json:"gif"`
	PatchID uint32          `json:"patchId"`
	Type    string          `json:"type"`
	Grid    json.RawMessage `json:"grid"`
	Enabled *bool           `json:"enabled"`
}

func openServer(t *testing.T, board *state.Board) string {
	t.Helper()
	app := server.BuildBoardApp(config.Config{}, board)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Listener(listener) }()
	t.Cleanup(func() {
		board.Close()
		_ = app.ShutdownWithTimeout(time.Second)
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return "ws://" + listener.Addr().String() + "/ws"
}

func openPeer(t *testing.T, address, origin string) *websocket.Conn {
	t.Helper()
	var headers http.Header
	if origin != "" {
		headers = http.Header{"Origin": {origin}}
	}
	peer, _, err := websocket.DefaultDialer.Dial(address, headers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	send(t, peer, `{"type":"get_grid"}`)
	grid, _ := readColor(t, peer)
	if grid != (state.Grid{}) {
		t.Fatal("expected a fresh empty board")
	}
	return peer
}

func send(t *testing.T, peer *websocket.Conn, command string) {
	t.Helper()
	if err := peer.WriteMessage(websocket.TextMessage, []byte(command)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, peer *websocket.Conn, kind string) boardFrame {
	t.Helper()
	_ = peer.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := peer.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 32768 {
		t.Fatal("frame exceeds the LED transport limit")
	}
	var frame boardFrame
	if err := json.Unmarshal(data, &frame); err != nil || frame.Type != kind {
		t.Fatalf("expected %q, got %q (%v)", kind, frame.Type, err)
	}
	return frame
}

func readColor(t *testing.T, c *websocket.Conn) (state.Grid, bool) {
	t.Helper()
	frame := read(t, c, "color")
	grid, err := state.DecodeGrid(frame.Grid)
	if err != nil || frame.Enabled == nil {
		t.Fatalf("invalid color frame: %v", err)
	}
	return grid, *frame.Enabled
}

func stroke(red, x int) []byte {
	return fmt.Appendf(nil, `{"type":"patch","pixels":[{"x":0,"y":2,"rgb":[%d,255,255]},{"x":%d,"y":2,"rgb":[%d,255,255]}]}`, red, x, red)
}

func TestConcurrentWebSocketStrokesAndModeRestore(t *testing.T) {
	var automatic state.Grid
	automatic[4][5] = state.RGB{12, 34, 56}
	board := state.New(state.Saved{}, nil, func(time.Time) state.Grid { return automatic }, time.Now())
	address := openServer(t, board)
	origin := strings.Replace(strings.TrimSuffix(address, "/ws"), "ws:", "http:", 1)
	a := openPeer(t, address, origin)
	b := openPeer(t, address, origin)
	led := openPeer(t, address, "")
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, change := range []struct {
		peer   *websocket.Conn
		red, x int
	}{{a, 10, 1}, {b, 20, 2}} {
		go func() {
			<-start
			result <- change.peer.WriteMessage(websocket.TextMessage, stroke(change.red, change.x))
		}()
	}
	close(start)
	for range 2 {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	first, _ := readColor(t, led)
	final, _ := readColor(t, led)
	if final[2][1] != (state.RGB{10, 255, 255}) || final[2][2] != (state.RGB{20, 255, 255}) {
		t.Fatal("a disjoint pixel disappeared")
	}
	if !((first[2][0][0] == 10 && final[2][0][0] == 20) || (first[2][0][0] == 20 && final[2][0][0] == 10)) {
		t.Fatal("shared pixel does not reflect commit order")
	}
	for _, peer := range []*websocket.Conn{a, b} {
		for _, want := range []state.Grid{first, final} {
			if got, _ := readColor(t, peer); got != want {
				t.Fatal("peers observed different commit order")
			}
		}
	}
	send(t, a, `{"type":"dw_toggle","enabled":true}`)
	for _, peer := range []*websocket.Conn{a, b, led} {
		if got, enabled := readColor(t, peer); !enabled || got != automatic {
			t.Fatal("expected automatic frame and enabled flag together")
		}
	}
	send(t, b, `{"type":"clear"}`)
	read(t, b, "error")
	send(t, b, string(stroke(30, 3)))
	read(t, b, "error")
	send(t, b, `{"type":"dw_toggle","enabled":false}`)
	if got, enabled := readColor(t, led); enabled || got != final {
		t.Fatal("manual drawing was not restored")
	}
	send(t, a, `{"type":"clear"}`)
	if got, enabled := readColor(t, led); enabled || got != (state.Grid{}) {
		t.Fatal("manual clear did not blank the board")
	}
}

func TestWebSocketValidationAndRecovery(t *testing.T) {
	address := openServer(t, state.New(state.Saved{}, nil, nil, time.Now()))
	conn, response, err := websocket.DefaultDialer.Dial(address, http.Header{"Origin": {"https://other.example"}})
	if conn != nil {
		conn.Close()
	}
	if response != nil {
		defer response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin was not rejected: %v", err)
	}
	peer := openPeer(t, address, "")
	for _, invalid := range []string{
		`{`, `null`, `{"type":"color","grid":[]}`, `{"type":"dw_toggle"}`, `{"type":"dw_toggle","enabled":true,"pixels":false}`,
		`{"type":"patch","pixels":[]}`, `{"type":"patch","pixels":[{"y":0,"rgb":[0,0,0]}]}`,
		`{"type":"patch","pixels":[{"x":0,"y":0,"rgb":[0,null,0]}]}`,
		`{"type":"patch","pixels":[{"x":0,"y":0,"rgb":[256,0,0]}]}`,
		`{"type":"patch","pixels":[{"x":0,"y":0,"rgb":[255,0,0]},{"x":64,"y":0,"rgb":[0,0,0]}]}`,
	} {
		send(t, peer, invalid)
		read(t, peer, "error")
	}
	send(t, peer, `{"type":"ping"}`)
	read(t, peer, "pong")
	send(t, peer, `{"type":"get_grid"}`)
	if got, enabled := readColor(t, peer); enabled || got != (state.Grid{}) {
		t.Fatal("invalid input changed the board")
	}
	send(t, peer, strings.Repeat("x", 96*1024+1))
	if _, _, err := peer.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
		t.Fatalf("oversized command did not close the connection: %v", err)
	}
	openPeer(t, address, "") // A new connection can still sync.
}

func TestPatchReceiptFollowsVisibleCommit(t *testing.T) {
	address := openServer(t, state.New(state.Saved{}, nil, nil, time.Now()))
	peer := openPeer(t, address, "")
	send(t, peer, `{"type":"patch","patchId":7,"pixels":[{"x":3,"y":2,"rgb":[99,0,0]}]}`)
	grid, _ := readColor(t, peer)
	if grid[2][3][0] != 99 || read(t, peer, "patch_done").PatchID != 7 {
		t.Fatal("preview must remain until the committed pixel is available")
	}
	send(t, peer, `{"type":"patch","patchId":8,"pixels":[]}`)
	if read(t, peer, "patch_done").PatchID != 8 {
		t.Fatal("rejected preview must be released")
	}
	read(t, peer, "error")
}

func TestFullBoardPatchFitsLEDFrameLimit(t *testing.T) {
	address := openServer(t, state.New(state.Saved{}, nil, nil, time.Now()))
	peer := openPeer(t, address, "")
	var command strings.Builder
	command.WriteString(`{"type":"patch","pixels":[`)
	var want state.Grid
	for y := range state.Height {
		for x := range state.Width {
			if x+y > 0 {
				command.WriteByte(',')
			}
			fmt.Fprintf(&command, `{"x":%d,"y":%d,"rgb":[255,255,255]}`, x, y)
			want[y][x] = state.RGB{255, 255, 255}
		}
	}
	command.WriteString(`]}`)
	send(t, peer, command.String())
	if grid, enabled := readColor(t, peer); grid != want || enabled {
		t.Fatal("full-board patch didn't produce the expected LED frame")
	}
}
