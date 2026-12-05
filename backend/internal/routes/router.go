package routes

import (
	"path/filepath"

	"github.com/gofiber/fiber/v2"
	"michaellutz.org/picture-it/internal/state"
)

func CreateRoutes(app *fiber.App, frontendDir string, board *state.Board) {

	app.Get("/favicon.ico", func(c *fiber.Ctx) error {
		return c.SendFile(filepath.Join(frontendDir, "static/images/favicon.ico"))
	})

	app.Get("/", func(c *fiber.Ctx) error {
		return c.Render("index", nil)
	})

	wsRouter := app.Group("/ws")
	app.Post("/api/gif", gifUpload(board))
	SetWebsocketRoutes(wsRouter, board)
}
