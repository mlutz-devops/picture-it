package dateweather

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"michaellutz.org/picture-it/internal/state"
)

//go:embed sprites.json
var artwork []byte

type sprite struct {
	Rows   []string
	Colors []state.RGB
}

var sprites = loadSprites()

func loadSprites() map[string]sprite {
	var raw map[string]struct {
		Rows   []string `json:"rows"`
		Colors []string `json:"colors"`
	}
	if err := json.Unmarshal(artwork, &raw); err != nil {
		panic(err)
	}
	result := make(map[string]sprite, len(raw))
	for key, image := range raw {
		s := sprite{Rows: image.Rows}
		for _, hex := range image.Colors {
			value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
			if err != nil {
				panic(err)
			}
			s.Colors = append(s.Colors, state.RGB{uint8(value >> 16), uint8(value >> 8), uint8(value)})
		}
		if len(s.Colors) == 0 {
			s.Colors = []state.RGB{{255, 255, 255}}
		}
		result[key] = s
	}
	return result
}

func blit(grid *state.Grid, key string, x, y int) {
	s := sprites[key]
	for row, line := range s.Rows {
		for col, index := range line {
			if index == '0' || x+col < 0 || x+col >= state.Width || y+row < 0 || y+row >= state.Height {
				continue
			}
			n := int(index - '0')
			if index >= 'a' {
				n = int(index-'a') + 10
			}
			grid[y+row][x+col] = s.Colors[n-1]
		}
	}
}

func icon(grid *state.Grid, name string) {
	s := sprites[name]
	blit(grid, name, (30-len(s.Rows[0]))/2, (state.Height-len(s.Rows))/2)
}

func text(grid *state.Grid, value string, center, y int) {
	x := center - (len(value)*6-1)/2
	for _, char := range value {
		blit(grid, string(char), x, y)
		x += 6
	}
}

func render(now time.Time, observation observation, hasWeather bool) state.Grid {
	var grid state.Grid
	if hasWeather && now.Unix()/10%2 == 1 {
		name := "cloud"
		switch id := observation.ID; {
		case id >= 200 && id < 600:
			name = "raincloud"
		case id >= 600 && id < 700:
			name = "snowcloud"
		case id == 800:
			name = "sun"
		}
		icon(&grid, name)
		text(&grid, strconv.Itoa(observation.Temp)+"*", 47, 13)
		return grid
	}
	var name string
	switch m := now.Month(); {
	case now.Hour() < 7 || now.Hour() > 20:
		name = "moon"
	case m == time.December || m <= time.February:
		name = "snowman"
	case m <= time.May:
		name = "flower"
	case m <= time.August:
		name = "summer"
	default:
		name = "leaf"
	}
	icon(&grid, name)
	text(&grid, strings.ToLower(now.Format("Mon")), 46, 2)
	text(&grid, strings.ToLower(now.Format("Jan 2")), 46, 12)
	text(&grid, now.Format("3:04"), 46, 22)
	return grid
}
