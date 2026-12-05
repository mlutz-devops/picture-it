// Package gifboard converts a bounded GIF into panel-sized display frames.
package gifboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"math"
	"time"

	"michaellutz.org/picture-it/internal/state"
)

const MaxBytes = 4 << 20

var invalid = errors.New("invalid GIF")

// Inspect block lengths before DecodeAll allocates any frame buffers. The
// logical screen budget counts full frames even for small update rectangles.
func inspect(data []byte) error {
	if len(data) > MaxBytes {
		return errors.New("GIF exceeds 4 MiB")
	}
	if len(data) < 13 || (string(data[:6]) != "GIF87a" && string(data[:6]) != "GIF89a") {
		return invalid
	}
	size := func(b []byte) int64 { return int64(binary.LittleEndian.Uint16(b)) }
	w, h := size(data[6:]), size(data[8:])
	pixels := w * h
	if pixels == 0 || pixels > 4_000_000 {
		return errors.New("invalid GIF canvas size (maximum 4 million pixels)")
	}
	table := func(flags byte) int {
		if flags&128 == 0 {
			return 0
		}
		return 6 << (flags & 7)
	}
	pos, count := 13+table(data[10]), 0
	for pos < len(data) {
		tag := data[pos]
		pos++
		switch tag {
		case 0x3b:
			if count == 0 || pos != len(data) {
				return invalid
			}
			return nil
		case 0x21:
			if len(data)-pos < 2 {
				return invalid
			}
			label, header := data[pos], data[pos+1]
			switch label {
			case 0xfe: // comment consists only of sub-blocks
			case 0xf9:
				if header != 4 {
					return invalid
				}
			case 0x01:
				if header != 12 {
					return invalid
				}
			case 0xff:
				if header != 10 && header != 11 {
					return invalid
				}
			default:
				return invalid
			}
			pos++
		case 0x2c:
			if len(data)-pos < 9 {
				return invalid
			}
			rect := data[pos : pos+9]
			pos += 9
			fw, fh := size(rect[4:]), size(rect[6:])
			if fw == 0 || fh == 0 || size(rect)+fw > w || size(rect[2:])+fh > h {
				return invalid
			}
			count++
			if count > 300 || pixels*int64(count) > 64_000_000 {
				return errors.New("GIF exceeds 300 frames or 64 million decoded pixels")
			}
			pos += table(rect[8]) + 1 // local color table and LZW code size
		default:
			return invalid
		}
		for {
			if pos >= len(data) {
				return invalid
			}
			n := int(data[pos])
			pos += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return invalid
}

func Decode(data []byte, crop bool, dx, dy int) (*state.Animation, error) {
	if err := inspect(data); err != nil {
		return nil, err
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, invalid
	}
	w, h := g.Config.Width, g.Config.Height
	scale := math.Min
	if crop {
		scale = math.Max
	}
	s := scale(float64(state.Width)/float64(w), float64(state.Height)/float64(h))
	dw, dh := max(1, int(math.Round(float64(w)*s))), max(1, int(math.Round(float64(h)*s)))
	cx, cy := (state.Width-dw)>>1, (state.Height-dh)>>1
	if dx < 1-dw-cx || dx > state.Width-1-cx || dy < 1-dh-cy || dy > state.Height-1-cy {
		return nil, errors.New("GIF position outside panel")
	}
	left, top := cx+dx, cy+dy
	// Nearest-neighbor sampling commutes with compositing: keep the canvas
	// and the restore-previous snapshot at panel resolution, even for crops.
	a := &state.Animation{Loops: g.LoopCount}
	var canvas state.Grid
	for i, f := range g.Image {
		before := canvas
		var bg state.RGB
		if pal, ok := g.Config.ColorModel.(color.Palette); ok && int(g.BackgroundIndex) < len(pal) {
			r, g, b, _ := pal[g.BackgroundIndex].RGBA()
			bg = state.RGB{byte(r >> 8), byte(g >> 8), byte(b >> 8)}
		}
		for _, c := range f.Palette {
			if _, _, _, alpha := c.RGBA(); alpha == 0 {
				bg = state.RGB{}
				break
			}
		}
		disposed := before
		for y := 0; y < state.Height; y++ {
			for x := 0; x < state.Width; x++ {
				px, py := x-left, y-top
				if px < 0 || py < 0 || px >= dw || py >= dh {
					continue
				}
				sx, sy := int((2*int64(px)+1)*int64(w)/(2*int64(dw))), int((2*int64(py)+1)*int64(h)/(2*int64(dh)))
				if i == 0 {
					canvas[y][x] = bg
					before[y][x] = bg
					disposed[y][x] = bg
				}
				if !image.Pt(sx, sy).In(f.Rect) {
					continue
				}
				disposed[y][x] = bg
				r, g, b, alpha := f.At(sx, sy).RGBA()
				if alpha != 0 {
					canvas[y][x] = state.RGB{byte(r >> 8), byte(g >> 8), byte(b >> 8)}
				}
			}
		}
		a.Frames = append(a.Frames, canvas)
		delay := g.Delay[i]
		if delay == 0 {
			delay = 10
		}
		a.Duration += time.Duration(max(2, delay)) * 10 * time.Millisecond
		a.Ends = append(a.Ends, a.Duration)
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			canvas = disposed
		case gif.DisposalPrevious:
			canvas = before
		}
	}
	return a, nil
}
