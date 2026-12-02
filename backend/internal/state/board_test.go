package state

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type rejectedStore struct{}

func (rejectedStore) Save(context.Context, Saved) error { return errors.New("Redis down") }

func TestFailedPersistenceDoesNotPublish(t *testing.T) {
	b := New(Saved{}, rejectedStore{}, nil, time.Now())
	reply, done, frames := b.Subscribe()
	defer done()
	reply(nil)
	before := <-frames
	if err := b.Apply([]Pixel{{X: 4, Y: 4, RGB: RGB{1, 2, 3}}}, false); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	if err := b.SetMode(true); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	select {
	case <-frames:
		t.Fatal("broadcast before successful save")
	default:
	}
	reply(nil)
	if got := <-frames; string(got) != string(before) {
		t.Fatal("failed save mutated the snapshot")
	}
}

func TestSlowPeerDoesNotBlockUpdates(t *testing.T) {
	b := New(Saved{}, nil, nil, time.Now())
	_, done, frames := b.Subscribe()
	defer done()
	for i := range 32 {
		if err := b.Apply([]Pixel{{X: i, Y: 0, RGB: RGB{1, 2, 3}}}, false); err != nil {
			t.Fatal(err)
		}
	}
	if b.Count() != 0 {
		t.Fatal("slow peer was not removed")
	}
	for range frames {
	}
	reply, done, fast := b.Subscribe()
	defer done()
	reply(nil)
	var frame struct{ Grid Grid }
	if err := json.Unmarshal(<-fast, &frame); err != nil || frame.Grid[0][31] != (RGB{1, 2, 3}) {
		t.Fatal("a new peer did not receive the latest committed pixels")
	}
}
