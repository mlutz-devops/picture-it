package main

import (
	"context"
	"log"
	"os"
	"time"

	"michaellutz.org/picture-it/internal/config"
	"michaellutz.org/picture-it/internal/dateweather"
	"michaellutz.org/picture-it/internal/redisclient"
	"michaellutz.org/picture-it/internal/server"
	"michaellutz.org/picture-it/internal/state"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = "config.yaml"
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		return err
	}
	weather, err := dateweather.New(cfg.WeatherTZ, cfg.WeatherCity, cfg.WeatherAPIKey)
	if err != nil {
		return err
	}
	redisClient, err := redisclient.NewClient(cfg)
	if err != nil {
		return err
	}
	defer redisClient.Close()
	store := redisclient.BoardStore{Client: redisClient}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	saved, err := store.Load(ctx)
	cancel()
	if err != nil {
		return err
	}
	board := state.New(saved, store, weather.Render, time.Now())
	shutdown, err := server.RunApp(cfg, board)
	if err != nil {
		return err
	}
	defer shutdown()
	runtime, stop := context.WithCancel(context.Background())
	defer stop()
	go weather.Run(runtime, board)
	server.ShutdownGracefully()
	return nil
}
