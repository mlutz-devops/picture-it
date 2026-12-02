package test

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"michaellutz.org/picture-it/internal/config"
	"michaellutz.org/picture-it/internal/server"
)

func TestServerRoutes(t *testing.T) {
	frontend := t.TempDir()
	if err := os.MkdirAll(filepath.Join(frontend, "templates"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frontend, "templates/index.html"), []byte("test frontend"), 0644); err != nil {
		t.Fatal(err)
	}
	app := server.BuildApp(config.Config{FrontendDir: frontend})
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", 200, "test frontend"},
		{"/ws/sockets", 200, "Conn Count: 0"},
		{"/ws", 426, "Upgrade Required"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			response, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != tc.status || string(body) != tc.body {
				t.Fatalf("got %d %q, want %d %q", response.StatusCode, body, tc.status, tc.body)
			}
		})
	}
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("port: \"8081\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FRONTEND_DIR", "/custom/frontend")
	t.Setenv("REDIS_HOST", "test-redis")
	t.Setenv("WEATHER_API_KEY", "test-key")
	t.Setenv("WEATHER_CITY", "Dublin,IE")
	t.Setenv("WEATHER_TIMEZONE", "Europe/Dublin")
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8081" || cfg.FrontendDir != "/custom/frontend" || cfg.RedisHost != "test-redis" {
		t.Fatal("unexpected server or Redis configuration")
	}
	if cfg.WeatherAPIKey != "test-key" || cfg.WeatherCity != "Dublin,IE" || cfg.WeatherTZ != "Europe/Dublin" {
		t.Fatal("unexpected weather configuration")
	}
}
