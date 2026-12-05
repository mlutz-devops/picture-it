package routes

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
	"michaellutz.org/picture-it/internal/gifboard"
	"michaellutz.org/picture-it/internal/state"
)

func gifUpload(board *state.Board) fiber.Handler {
	busy := make(chan struct{}, 1)
	return func(c *fiber.Ctx) error {
		// A raw image/gif body cannot be submitted by a cross-origin HTML form.
		if c.Get("Content-Type") != "image/gif" || c.Get("Content-Encoding") != "" {
			return fiber.ErrUnsupportedMediaType
		}
		mode := c.Query("framing", "fit")
		x, e1 := strconv.Atoi(c.Query("x", "0"))
		y, e2 := strconv.Atoi(c.Query("y", "0"))
		if (mode != "fit" && mode != "crop") || e1 != nil || e2 != nil {
			return fiber.ErrBadRequest
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			return fiber.NewError(429, "Another GIF is being processed. Try again.")
		}
		animation, err := gifboard.Decode(c.BodyRaw(), mode == "crop", x, y)
		if err != nil {
			return fiber.NewError(400, err.Error())
		}
		if err := board.Play(animation); err != nil {
			return fiber.ErrServiceUnavailable
		}
		return c.SendStatus(204)
	}
}
