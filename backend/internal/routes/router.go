package routes

import (
	"path/filepath"

	"github.com/gofiber/fiber/v2"
)

func CreateRoutes(app *fiber.App, frontendDir string) {

	app.Get("/favicon.ico", func(c *fiber.Ctx) error {
		return c.SendFile(filepath.Join(frontendDir, "static/images/favicon.ico"))
	})

	app.Get("/", func(c *fiber.Ctx) error {
		return c.Render("index", nil)
	})

	wsRouter := app.Group("/ws")
	SetWebsocketRoutes(wsRouter)
}
