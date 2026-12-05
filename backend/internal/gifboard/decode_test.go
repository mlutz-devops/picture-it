package gifboard

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"

	"michaellutz.org/picture-it/internal/state"
)

func encode(t *testing.T, g *gif.GIF) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPositionTransparencyAndDisposal(t *testing.T) {
	pal := color.Palette{color.Black, color.RGBA{255, 0, 0, 255}, color.White, color.Transparent}
	base := image.NewPaletted(image.Rect(0, 0, 2, 2), pal)
	base.Pix = []byte{1, 1, 1, 1}
	patch := image.NewPaletted(image.Rect(0, 0, 1, 1), pal)
	patch.Pix[0] = 2
	transparent := image.NewPaletted(image.Rect(0, 0, 1, 1), pal)
	transparent.Pix[0] = 3
	data := encode(t, &gif.GIF{Image: []*image.Paletted{base, patch, transparent, transparent}, Delay: []int{5, 6, 7, 8}, Disposal: []byte{1, 3, 2, 1}})
	a, err := Decode(data, false, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	red, white := state.RGB{255, 0, 0}, state.RGB{255, 255, 255}
	for i, want := range []state.RGB{red, white, red, {}} {
		if a.Frames[i][1][18] != want || a.Frames[i][1][17] != (state.RGB{}) || a.Frames[i][20][36] != red {
			t.Fatalf("bad fit/offset/composite at frame %d", i)
		}
	}
	if a.Duration != 260*time.Millisecond {
		t.Fatal(a.Ends)
	}
	a, err = Decode(data, true, 0, 0)
	if err != nil || a.Frames[0][0][0] != red {
		t.Fatal("crop should fill the panel", err)
	}
}

func TestRejectBeforeDecoding(t *testing.T) {
	f := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White})
	g := &gif.GIF{}
	for range 301 {
		g.Image = append(g.Image, f)
		g.Delay = append(g.Delay, 1)
	}
	data := encode(t, g)
	if inspect(data) == nil {
		t.Fatal("accepted 301 frames")
	}
	g.Image, g.Delay = g.Image[:17], g.Delay[:17]
	g.Config = image.Config{Width: 2000, Height: 2000, ColorModel: f.Palette}
	data = encode(t, g)
	if inspect(data) == nil {
		t.Fatal("accepted over 64M decoded pixels")
	}
	if _, err := Decode([]byte("not a GIF"), false, 0, 0); err == nil {
		t.Fatal("accepted invalid input")
	}
}
