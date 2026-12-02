package dateweather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"michaellutz.org/picture-it/internal/state"
)

func TestWeatherCacheAndRendering(t *testing.T) {
	s, err := New("America/New_York", "Newark,US", "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 1, 1, 13, 0, 10, 0, time.UTC) // 8:00 in Newark, weather slot.
	date := s.Render(start)
	if date == (state.Grid{}) || date != render(start.In(s.location), observation{}, false) {
		t.Fatal("expected local date fallback")
	}
	calls := 0
	s.fetch = func(context.Context) (observation, error) {
		calls++
		if calls == 1 {
			return observation{-5, 600}, nil
		}
		return observation{}, errors.New("provider unavailable")
	}
	if err := s.refresh(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	weather := s.Render(start)
	if date == weather || weather == (state.Grid{}) {
		t.Fatal("weather frame did not render")
	}
	if err := s.refresh(t.Context(), start.Add(ttl-time.Second)); err != nil || calls != 1 {
		t.Fatal("cache was not reused")
	}
	if err := s.refresh(t.Context(), start.Add(ttl)); err == nil || calls != 2 {
		t.Fatal("expected refresh failure")
	}
	if got := s.Render(start.Add(ttl)); got != weather {
		t.Fatal("last good data should survive a failed refresh")
	}
	if err := s.refresh(t.Context(), start.Add(ttl+retry-time.Second)); err != nil || calls != 2 {
		t.Fatal("retry did not back off")
	}
	if at := start.Add(maxStale); s.Render(at) != render(at.In(s.location), observation{}, false) {
		t.Fatal("stale weather was not discarded")
	}
	if at := start.Add(-time.Second); s.Render(at) != render(at.In(s.location), observation{}, false) {
		t.Fatal("date and weather did not alternate")
	}
}

func TestAllSpritesRender(t *testing.T) {
	for name, p := range sprites {
		var grid state.Grid
		blit(&grid, name, 0, 0)
		if len(p.Rows) != 7 && grid == (state.Grid{}) {
			t.Errorf("blank sprite %q", name)
		}
	}
	var grid state.Grid
	blit(&grid, "snowman", 0, 0)
	if grid[7][10] != (state.RGB{241, 241, 241}) || grid[10][9] != (state.RGB{}) {
		t.Fatal("snowman highlight or black eye changed")
	}
}

func TestWeatherRequest(t *testing.T) {
	request := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("q") != "Newark, US" || q.Get("appid") != "test-key" || q.Get("units") != "imperial" {
			t.Error("request parameters not encoded correctly")
		}
		switch r.URL.Path {
		case "/ok":
			fmt.Fprint(w, `{"main":{"temp":-4.1},"weather":[{"id":800}]}`)
		case "/missing":
			fmt.Fprint(w, `{"main":{},"weather":[{"id":800}]}`)
		case "/large":
			fmt.Fprint(w, strings.Repeat("x", 65537))
		default:
			http.Error(w, "test-key", http.StatusUnauthorized)
		}
	}))
	defer request.Close()
	for _, path := range []string{"/ok", "/missing", "/large", "/error"} {
		got, err := fetchWeather(t.Context(), request.Client(), request.URL+path, "Newark, US", "test-key")
		if path == "/ok" {
			if err != nil || got != (observation{-5, 800}) {
				t.Fatalf("weather decode: %+v %v", got, err)
			}
		} else if err == nil || strings.Contains(err.Error(), "test-key") {
			t.Fatalf("unexpected provider error: %v", err)
		}
	}
	request.Close()
	if _, err := fetchWeather(t.Context(), request.Client(), request.URL, "Newark, US", "test-key"); err == nil || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("network error leaked request URL: %v", err)
	}
}

func TestRunWithNoPeersAndLateWeather(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := New("UTC", "", "")
		if err != nil {
			t.Fatal(err)
		}
		started, finish := make(chan struct{}), make(chan struct{})
		s.fetch = func(ctx context.Context) (observation, error) {
			close(started)
			select {
			case <-finish:
				return observation{70, 800}, nil
			case <-ctx.Done():
				return observation{}, ctx.Err()
			}
		}
		var manual state.Grid
		manual[1][2] = state.RGB{1, 2, 3}
		board := state.New(state.Saved{Manual: manual, Enabled: true}, nil, s.Render, time.Now())
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.Run(ctx, board)
		<-started
		before := s.Render(time.Now())
		// The clock advances even with no browser and while a provider request is blocked.
		time.Sleep(time.Minute + time.Second)
		synctest.Wait()
		reply, unsub, frames := board.Subscribe()
		defer unsub()
		snapshot := func() state.Grid {
			t.Helper()
			var frame struct{ Grid state.Grid }
			if err := json.Unmarshal(<-frames, &frame); err != nil {
				t.Fatal(err)
			}
			return frame.Grid
		}
		reply(nil)
		if got := snapshot(); got == before || got != s.Render(time.Now()) {
			t.Fatal("background clock did not advance")
		}
		if err := board.SetMode(false); err != nil {
			t.Fatal(err)
		}
		if got := snapshot(); got != manual {
			t.Fatal("disable did not restore the manual drawing")
		}
		close(finish)
		time.Sleep(12 * time.Second)
		synctest.Wait()
		select {
		case <-frames:
			t.Fatal("late weather published after disable")
		default:
		}
		reply(nil)
		if got := snapshot(); got != manual {
			t.Fatal("late weather changed the manual drawing")
		}
	})
}
