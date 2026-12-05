package server

import (
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/template/html/v2"
	"michaellutz.org/picture-it/internal/config"
	"michaellutz.org/picture-it/internal/gifboard"
	"michaellutz.org/picture-it/internal/routes"
	"michaellutz.org/picture-it/internal/state"
)

func BuildApp(env config.Config) *fiber.App {
	return BuildBoardApp(env, state.New(state.Saved{}, nil, nil, time.Now()))
}

func BuildBoardApp(env config.Config, board *state.Board) *fiber.App {
	frontendDir := env.FrontendDir
	if frontendDir == "" {
		frontendDir = "../frontend"
	}
	engine := html.New(filepath.Join(frontendDir, "templates"), ".html")

	app := fiber.New(fiber.Config{
		Views:     engine,
		BodyLimit: gifboard.MaxBytes,
	})
	app.Static("/static", filepath.Join(frontendDir, "static"))

	routes.CreateRoutes(app, frontendDir, board)

	return app
}

func RunApp(config config.Config, board *state.Board) (func(), error) {
	app := BuildBoardApp(config, board)
	listener, err := net.Listen("tcp", ":"+config.Port)
	if err != nil {
		return nil, err
	}

	go func() {
		if err := app.Listener(listener); err != nil {
			log.Printf("server stopped: %v", err)
		}
	}()
	return func() {
		board.Close()
		_ = app.ShutdownWithTimeout(6 * time.Second)
	}, nil
}

func ShutdownGracefully() {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	<-stop
}
