package redisclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
	"michaellutz.org/picture-it/internal/state"
)

const boardKey = "picture-it:board:v2"

type BoardStore struct{ Client *redis.Client }

func (s BoardStore) Save(ctx context.Context, saved state.Saved) error {
	payload, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return s.Client.Set(ctx, boardKey, payload, 0).Err()
}

func (s BoardStore) Load(ctx context.Context) (state.Saved, error) {
	var saved state.Saved
	var manual json.RawMessage
	var enabled *bool
	payload, err := s.Client.Get(ctx, boardKey).Bytes()
	newRecord := err == nil
	switch {
	case newRecord:
		var record struct {
			Manual  json.RawMessage `json:"manual"`
			Enabled *bool           `json:"enabled"`
		}
		if err := json.Unmarshal(payload, &record); err != nil || record.Enabled == nil {
			return saved, errors.New("invalid saved board record")
		}
		manual, enabled = record.Manual, record.Enabled
	case errors.Is(err, redis.Nil):
		legacy, err := s.Client.MGet(ctx, "picture-it:grid", "picture-it:date-weather-enabled").Result()
		if err != nil {
			return saved, err
		}
		if grid, ok := legacy[0].(string); ok && grid != "null" {
			manual = json.RawMessage(grid)
		}
		if mode, ok := legacy[1].(string); ok {
			if err := json.Unmarshal([]byte(mode), &enabled); err != nil || enabled == nil {
				return saved, errors.New("invalid legacy date/weather mode")
			}
		}
	default:
		return saved, err
	}
	if enabled != nil {
		saved.Enabled = *enabled
	}
	if len(manual) != 0 || newRecord {
		saved.Manual, err = state.DecodeGrid(manual)
		if err != nil {
			return saved, fmt.Errorf("invalid saved grid: %w", err)
		}
	}
	return saved, nil
}
