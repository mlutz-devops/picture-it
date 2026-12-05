package routes

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"michaellutz.org/picture-it/internal/state"
)

const (
	maxCommandBytes = 96 * 1024 // Fits one compact patch covering all 2048 pixels.
	writeTimeout    = 5 * time.Second
	readTimeout     = 75 * time.Second
)

func SetWebsocketRoutes(router fiber.Router, board *state.Board) {
	router.Get("/sockets", func(c *fiber.Ctx) error {
		return c.SendString(fmt.Sprintf("Conn Count: %d", board.Count()))
	})
	router.Get("/", func(c *fiber.Ctx) error {
		if !websocket.IsWebSocketUpgrade(c) {
			return fiber.ErrUpgradeRequired
		}
		// Browsers must be same-origin; the device does not send Origin. Auth,
		// if required, still belongs at the reverse proxy (e.g. Cloudflare Access).
		if origin := c.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, string(c.Request().Header.Host())) {
				return fiber.ErrForbidden
			}
		}
		return c.Next()
	}, websocket.New(func(c *websocket.Conn) {
		if format := c.Query("format"); format == "rgb888" || format == "rgb888-delta" {
			servePanel(c, board, format == "rgb888-delta")
			return
		}
		reply, unsubscribe, frames := board.Subscribe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			writeFrames(c, frames)
		}()
		defer func() {
			unsubscribe()
			_ = c.Close()
			<-done // Fiber pools its connection wrapper after this handler returns.
		}()
		c.SetReadLimit(maxCommandBytes)
		refresh := func(string) error { return c.SetReadDeadline(time.Now().Add(readTimeout)) }
		c.SetPongHandler(refresh)
		_ = refresh("")
		for {
			kind, payload, err := c.ReadMessage()
			if err != nil {
				return
			}
			_ = refresh("")
			if kind != websocket.TextMessage {
				reply(errorFrame("expected a text command"))
				continue
			}
			if err := handleMessage(board, reply, payload); err != nil {
				switch {
				case errors.Is(err, state.ErrStorage):
					log.Printf("board save failed: %v", err)
					reply(errorFrame(state.ErrStorage.Error()))
				default:
					reply(errorFrame(err.Error()))
				}
			}
		}
	}))
}

// One goroutine owns all application writes on a connection. Control replies
// sent by the websocket library's reader are safe to write concurrently.
func writeFrames(c *websocket.Conn, frames <-chan []byte) {
	defer c.Close()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case payload, ok := <-frames:
			if !ok {
				return
			}
			if c.SetWriteDeadline(time.Now().Add(writeTimeout)) != nil || c.WriteMessage(websocket.TextMessage, payload) != nil {
				return
			}
		case <-ticker.C:
			if c.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)) != nil {
				return
			}
		}
	}
}

func errorFrame(message string) []byte {
	payload, _ := json.Marshal(map[string]string{"type": "error", "message": message})
	return payload
}

func handleMessage(board *state.Board, reply func([]byte), payload []byte) error {
	var command struct {
		Type    string `json:"type"`
		PatchID uint32 `json:"patchId"`
		Enabled *bool  `json:"enabled"`
		Pixels  []struct {
			X   *int     `json:"x"`
			Y   *int     `json:"y"`
			RGB []*uint8 `json:"rgb"`
		} `json:"pixels"`
	}
	if err := json.Unmarshal(payload, &command); err != nil {
		return errors.New("invalid command")
	}
	switch command.Type {
	case "get_grid":
		reply(nil)
	case "ping":
		reply([]byte(`{"type":"pong"}`))
	case "dw_toggle":
		if command.Enabled == nil {
			return errors.New("expected a boolean mode")
		}
		return board.SetMode(*command.Enabled)
	case "clear":
		return board.Apply(nil, true)
	case "gif_stop":
		board.StopGIF()
		return nil
	case "patch":
		// The same per-peer queue delivers the committed board before this
		// receipt. On rejection, dropping the preview reveals the unchanged board.
		if command.PatchID != 0 {
			defer reply([]byte(fmt.Sprintf(`{"type":"patch_done","patchId":%d}`, command.PatchID)))
		}
		if len(command.Pixels) == 0 || len(command.Pixels) > state.Width*state.Height {
			return state.ErrPatch
		}
		pixels := make([]state.Pixel, 0, len(command.Pixels))
		for _, p := range command.Pixels {
			if p.X == nil || p.Y == nil || len(p.RGB) != 3 || p.RGB[0] == nil || p.RGB[1] == nil || p.RGB[2] == nil {
				return state.ErrPatch
			}
			pixels = append(pixels, state.Pixel{X: *p.X, Y: *p.Y, RGB: state.RGB{*p.RGB[0], *p.RGB[1], *p.RGB[2]}})
		}
		return board.Apply(pixels, false)
	default:
		return errors.New("unsupported command; reload the page if using an old client")
	}
	return nil
}
