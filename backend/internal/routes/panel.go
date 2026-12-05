package routes

import (
	"time"

	"github.com/gofiber/contrib/websocket"
	"michaellutz.org/picture-it/internal/state"
)

// The device grants one frame of credit after each completed render. While
// idle its request stays pending, but control frames still get processed.
func servePanel(c *websocket.Conn, board *state.Board, hybrid bool) {
	frames, unsubscribe := board.SubscribePanel()
	defer unsubscribe()
	ready, stop, done := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		defer c.Close()
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		var pending <-chan []byte
		var lastSent []byte // The next request acknowledges this render on this connection.
		for {
			select {
			case <-stop:
				return
			case <-ready:
				pending = frames
			case pixels, ok := <-pending:
				if !ok {
					return
				}
				packet := pixels
				if hybrid {
					packet = panelUpdate(lastSent, pixels)
					if packet == nil {
						continue
					} // Same pixels: keep this request pending.
				}
				if c.SetWriteDeadline(time.Now().Add(writeTimeout)) != nil || c.WriteMessage(websocket.BinaryMessage, packet) != nil {
					return
				}
				lastSent = pixels
				pending = nil
			case <-ticker.C:
				if c.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)) != nil {
					return
				}
			}
		}
	}()
	defer func() { close(stop); <-done }()
	c.SetReadLimit(32)
	refresh := func(string) error { return c.SetReadDeadline(time.Now().Add(readTimeout)) }
	c.SetPongHandler(refresh)
	_ = refresh("")
	for {
		kind, payload, err := c.ReadMessage()
		if err != nil || kind != websocket.TextMessage || string(payload) != "next" {
			return
		}
		_ = refresh("")
		select {
		case ready <- struct{}{}:
		default:
		}
	}
}

// 0 = full RGB, 1 = (big-endian uint16 pixel index, RGB) records. Because
// snapshots are immutable, the writer can retain its baseline without copying.
func panelUpdate(previous, current []byte) []byte {
	if previous != nil {
		var patch []byte
		for i := 0; i < len(current); i += 3 {
			if previous[i] == current[i] && previous[i+1] == current[i+1] && previous[i+2] == current[i+2] {
				continue
			}
			if patch == nil {
				patch = []byte{1}
			}
			if len(patch)+5 >= 1+len(current) {
				return append([]byte{0}, current...)
			}
			index := i / 3
			patch = append(patch, byte(index>>8), byte(index), current[i], current[i+1], current[i+2])
		}
		return patch
	}
	return append([]byte{0}, current...)
}
