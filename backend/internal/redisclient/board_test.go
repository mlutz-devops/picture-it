package redisclient

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"michaellutz.org/picture-it/internal/state"
)

func TestRedisBoard(t *testing.T) {
	binary := os.Getenv("REDIS_SERVER_BIN")
	if binary == "" {
		var err error
		binary, err = exec.LookPath("redis-server")
		if err != nil {
			t.Skip("redis-server not found; set REDIS_SERVER_BIN to run this test")
		}
	}
	dir := t.TempDir()
	start := func() (BoardStore, func()) {
		t.Helper()
		socket := filepath.Join(dir, "redis.sock")
		cmd := exec.Command(binary, "--port", "0", "--unixsocket", socket, "--dir", dir, "--appendonly", "yes", "--requirepass", "test-only")
		log, err := os.Create(filepath.Join(dir, "redis.log"))
		if err != nil {
			t.Fatal(err)
		}
		defer log.Close()
		cmd.Stdout, cmd.Stderr = log, log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, Password: "test-only", MaxRetries: -1})
		stopped := false
		stop := func() {
			if stopped {
				return
			}
			stopped = true
			client.Close()
			_ = cmd.Process.Signal(os.Interrupt)
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(stop)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := client.Ping(t.Context()).Err(); err == nil {
				return BoardStore{client}, stop
			}
			time.Sleep(20 * time.Millisecond)
		}
		payload, _ := os.ReadFile(log.Name())
		t.Fatalf("Redis did not start: %s", payload)
		return BoardStore{}, nil
	}
	store, stop := start()
	load := func() state.Saved {
		t.Helper()
		saved, err := store.Load(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	if got := load(); got != (state.Saved{}) {
		t.Fatal("fresh Redis board is not empty")
	}
	var legacy state.Grid
	legacy[31][63] = state.RGB{201, 91, 17}
	payload, _ := json.Marshal(legacy)
	if err := store.Client.MSet(t.Context(), "picture-it:grid", payload, "picture-it:date-weather-enabled", "true").Err(); err != nil {
		t.Fatal(err)
	}
	if got := load(); got != (state.Saved{Manual: legacy, Enabled: true}) {
		t.Fatal("legacy board was not imported")
	}
	var automatic state.Grid
	automatic[0][0] = state.RGB{255, 255, 255}
	render := func(time.Time) state.Grid { return automatic }
	b := state.New(load(), store, render, time.Now())
	if err := b.SetMode(false); err != nil {
		t.Fatal(err)
	}
	newColor := state.RGB{31, 53, 77}
	if err := b.Apply([]state.Pixel{{X: 10, Y: 11, RGB: newColor}}, false); err != nil {
		t.Fatal(err)
	}
	if err := b.SetMode(true); err != nil {
		t.Fatal(err)
	}
	b.Tick(time.Now().Add(time.Minute))
	stop()
	store, _ = start() // Restart using the same append-only volume.
	saved := load()
	legacy[11][10] = newColor
	if saved != (state.Saved{Manual: legacy, Enabled: true}) {
		t.Fatal("restart lost manual pixels or the mode setting")
	}
	if got, err := store.Client.Get(context.Background(), "picture-it:grid").Bytes(); err != nil || string(got) != string(payload) {
		t.Fatal("migration modified the legacy fallback key")
	}
	b = state.New(saved, store, render, time.Now())
	reply, done, frames := b.Subscribe()
	defer done()
	check := func(want state.Grid, enabled bool) {
		t.Helper()
		var frame struct {
			Grid    state.Grid
			Enabled bool
		}
		if err := json.Unmarshal(<-frames, &frame); err != nil || frame.Grid != want || frame.Enabled != enabled {
			t.Fatal("wrong frame after restart/mode change")
		}
	}
	reply(nil)
	check(automatic, true)
	if err := b.SetMode(false); err != nil {
		t.Fatal(err)
	}
	check(legacy, false)
}
