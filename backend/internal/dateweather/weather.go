package dateweather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
	_ "time/tzdata"

	"michaellutz.org/picture-it/internal/state"
)

const (
	endpoint = "https://api.openweathermap.org/data/2.5/weather"
	ttl      = 10 * time.Minute
	retry    = time.Minute
	maxStale = 6 * time.Hour
)

type observation struct{ Temp, ID int }

type Service struct {
	location *time.Location
	fetch    func(context.Context) (observation, error)
	mu       sync.RWMutex
	last     observation
	lastAt   time.Time
	next     time.Time
}

func New(zone, city, apiKey string) (*Service, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("invalid weather timezone: %w", err)
	}
	s := &Service{location: loc}
	if apiKey != "" {
		if city == "" {
			return nil, errors.New("weather city is required with an API key")
		}
		client := &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		s.fetch = func(ctx context.Context) (observation, error) {
			return fetchWeather(ctx, client, endpoint, city, apiKey)
		}
	}
	return s, nil
}

func fetchWeather(ctx context.Context, client *http.Client, address, city, apiKey string) (observation, error) {
	query := url.Values{"q": {city}, "appid": {apiKey}, "units": {"imperial"}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+query.Encode(), nil)
	if err != nil {
		return observation{}, errors.New("could not construct weather request")
	}
	response, err := client.Do(request)
	if err != nil {
		// A *url.Error includes the request URL, which contains the API key.
		return observation{}, errors.New("weather request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return observation{}, fmt.Errorf("weather provider returned HTTP %d", response.StatusCode)
	}
	const limit = 64 * 1024
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	var result struct {
		Main    struct{ Temp *float64 } `json:"main"`
		Weather []struct{ ID int }      `json:"weather"`
	}
	if err != nil || len(payload) > limit || json.Unmarshal(payload, &result) != nil || result.Main.Temp == nil ||
		*result.Main.Temp < -150 || *result.Main.Temp > 170 || len(result.Weather) == 0 || result.Weather[0].ID < 200 || result.Weather[0].ID > 804 {
		return observation{}, errors.New("invalid weather response")
	}
	return observation{int(math.Floor(*result.Main.Temp)), result.Weather[0].ID}, nil
}

// refresh is called by one worker. Rendering never waits for network IO.
func (s *Service) refresh(ctx context.Context, now time.Time) error {
	if s.fetch == nil || now.Before(s.next) {
		return nil
	}
	value, err := s.fetch(ctx)
	if err != nil {
		s.next = now.Add(retry)
		return err
	}
	s.next = now.Add(ttl)
	s.mu.Lock()
	s.last, s.lastAt = value, now
	s.mu.Unlock()
	return nil
}

func (s *Service) Render(now time.Time) state.Grid {
	s.mu.RLock()
	last, at := s.last, s.lastAt
	s.mu.RUnlock()
	return render(now.In(s.location), last, !at.IsZero() && now.Sub(at) < maxStale)
}

// Run drives the board clock even with no connected clients. The cache worker
// never publishes frames itself, so late fetches cannot overwrite manual mode.
func (s *Service) Run(ctx context.Context, board *state.Board) {
	if s.fetch != nil {
		go everySecond(ctx, func(now time.Time) {
			if board.Enabled() {
				if err := s.refresh(ctx, now); err != nil && ctx.Err() == nil {
					log.Printf("weather refresh: %v", err)
				}
			}
		})
	}
	everySecond(ctx, board.Tick)
}

func everySecond(ctx context.Context, run func(time.Time)) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		run(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
