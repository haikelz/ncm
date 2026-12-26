package noir

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()

	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}

	return file.Bytes()
}

func litPercent(f Frame) int {
	lit := 0
	for y := range ScreenH {
		for x := range ScreenW {
			if f.At(x, y) {
				lit++
			}
		}
	}

	return lit * 100 / (ScreenW * ScreenH)
}

func TestScreenPixelOrder(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 128, 64))
	for _, p := range []image.Point{{X: 0, Y: 0}, {X: 1, Y: 9}, {X: 127, Y: 63}} {
		img.SetGray(p.X, p.Y, color.Gray{Y: 255})
	}

	frames, ms, err := DecodeScreen(encodePNG(t, img), ScreenOptions{Threshold: 128})
	if err != nil || len(frames) != 1 || ms != 0 {
		t.Fatalf("%d frames, %d ms, %v", len(frames), ms, err)
	}

	s, d := openSim(t)
	if err := d.SetScreen(t.Context(), frames, 100); err != nil {
		t.Fatal(err)
	}

	want := make([]byte, 1024)
	want[0], want[9], want[1023] = 0x80, 0x40, 0x01

	if !bytes.Equal(s.Screen[:1024], want) {
		t.Error("pixels are in the wrong place")
	}
	if !bytes.Equal(s.Config[0x21:0x23], []byte{4, 1}) || !bytes.Equal(s.Config[0x27:0x29], []byte{100, 0}) {
		t.Errorf("config is % x", s.Config[:56])
	}
}

// Pure red has a brightness of 76 of 255. Without dithering it falls below the threshold and
// disappears; with dithering about 30% of the pixels light up, or 70% when inverted.
func TestDitherKeepsShadesOfAColorPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 128))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	file := encodePNG(t, img)

	for _, c := range []struct {
		options ScreenOptions
		min     int
		max     int
	}{
		{options: ScreenOptions{Threshold: 128}, min: 0, max: 0},
		{options: ScreenOptions{Threshold: 128, Dither: true}, min: 28, max: 32},
		{options: ScreenOptions{Threshold: 128, Dither: true, Invert: true}, min: 68, max: 72},
	} {
		frames, _, err := DecodeScreen(file, c.options)
		if err != nil {
			t.Fatal(err)
		}

		if lit := litPercent(frames[0]); lit < c.min || lit > c.max {
			t.Errorf("%+v: %d%% lit, want %d%% to %d%%", c.options, lit, c.min, c.max)
		}
	}
}

// The picture is 3:1 or 1:3 with a lit middle third, so each way of fitting lights other pixels.
func TestPicturesTakeTheDisplaysShape(t *testing.T) {
	for _, c := range []struct {
		fit    Fit
		width  int
		height int
		lit    image.Rectangle // on the display
	}{
		{fit: "", width: 300, height: 100, lit: image.Rect(32, 0, 96, 64)},
		{fit: FitFill, width: 100, height: 300, lit: image.Rect(0, 0, 128, 64)},
		{fit: FitStretch, width: 300, height: 100, lit: image.Rect(43, 0, 85, 64)},
		{fit: FitStretch, width: 100, height: 300, lit: image.Rect(0, 22, 128, 42)},
		{fit: FitWhole, width: 300, height: 100, lit: image.Rect(43, 11, 85, 53)},
		{fit: FitFill, width: 9000, height: 3000, lit: image.Rect(32, 0, 96, 64)},
		{fit: FitFill, width: 30, height: 10, lit: image.Rect(32, 0, 96, 64)},
	} {
		middle := image.Rect(c.width/3, 0, c.width*2/3, c.height)
		if c.height > c.width {
			middle = image.Rect(0, c.height/3, c.width, c.height*2/3)
		}

		img := image.NewGray(image.Rect(0, 0, c.width, c.height))
		draw.Draw(img, middle, image.White, image.Point{}, draw.Src)

		frames, _, err := DecodeScreen(encodePNG(t, img), ScreenOptions{Threshold: 128, Fit: c.fit})
		if err != nil {
			t.Fatal(err)
		}

		if wrong := pixelsOutside(frames[0], c.lit); wrong > 0 {
			t.Errorf("%q %d×%d: %d pixels differ", c.fit, c.width, c.height, wrong)
		}
	}
}

// pixelsOutside counts pixels that differ from a lit rectangle. One pixel either way at an edge
// is rounding.
func pixelsOutside(f Frame, lit image.Rectangle) int {
	wrong := 0
	for y := range ScreenH {
		for x := range ScreenW {
			p := image.Pt(x, y)
			mustLight := p.In(lit.Inset(1))
			mayLight := p.In(lit.Inset(-1))
			if f.At(x, y) && !mayLight || !f.At(x, y) && mustLight {
				wrong++
			}
		}
	}

	return wrong
}

// Only one 2:1 part of the picture is lit, so the lit share tells which part a frame holds.
func TestAreaPicksThePartOfThePicture(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 400, 400))
	lit := image.Rect(300, 50, 400, 100)
	draw.Draw(img, lit, image.White, image.Point{}, draw.Src)
	file := encodePNG(t, img)

	for _, c := range []struct {
		name string
		area Area
		want int
	}{
		{name: "exactly the lit part", area: Area{X: 0.875, Y: 0.1875, Zoom: 4}, want: 100},
		{name: "past the edge, so it stays inside", area: Area{X: 1, Y: 0.1875, Zoom: 4}, want: 100},
		{name: "half a frame to the left", area: Area{X: 0.75, Y: 0.1875, Zoom: 4}, want: 50},
		{name: "just below", area: Area{X: 0.875, Y: 0.3125, Zoom: 4}, want: 0},
		{name: "twice as wide and high", area: Area{X: 0.75, Y: 0.1875, Zoom: 2}, want: 25},
		{name: "the middle band misses it", area: Area{}, want: 0},
		{name: "the top half holds it in 1/16", area: Area{X: 0.5, Y: 0, Zoom: 1}, want: 6},
	} {
		frames, _, err := DecodeScreen(file, ScreenOptions{Threshold: 128, Area: c.area})
		if err != nil {
			t.Fatal(err)
		}

		if got := litPercent(frames[0]); got != c.want {
			t.Errorf("%s: %d%% lit, want %d%%", c.name, got, c.want)
		}
	}

	for _, a := range []Area{
		{X: 0.5, Y: 0.5, Zoom: 0.5},
		{X: 0.5, Y: 0.5, Zoom: 9},
		{X: -1, Y: 0.5, Zoom: 1},
		{X: 0.5, Y: math.NaN(), Zoom: 1},
		{X: 0.5, Y: 0.5, Zoom: math.NaN()},
	} {
		if _, _, err := DecodeScreen(file, ScreenOptions{Threshold: 128, Area: a}); err == nil {
			t.Errorf("%+v was accepted", a)
		}
	}
}

func TestGIFFramesBuildOnEachOther(t *testing.T) {
	palette := color.Palette{color.Transparent, color.White}
	left := image.NewPaletted(image.Rect(0, 0, 128, 64), palette)
	left.SetColorIndex(3, 4, 1)
	patch := image.NewPaletted(image.Rect(10, 20, 11, 21), palette)
	patch.SetColorIndex(10, 20, 1)

	g := &gif.GIF{
		Image:    []*image.Paletted{left, patch},
		Delay:    []int{5, 15},
		Disposal: []byte{gif.DisposalNone, gif.DisposalNone},
	}
	encode := func() []byte {
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}

		return b.Bytes()
	}

	frames, ms, err := DecodeScreen(encode(), ScreenOptions{Threshold: 128})
	if err != nil || len(frames) != 2 || ms != 100 {
		t.Fatalf("%d frames, %d ms, %v", len(frames), ms, err)
	}
	if frames[0].At(10, 20) || !frames[1].At(3, 4) || !frames[1].At(10, 20) {
		t.Error("the second frame does not build on the first")
	}

	for len(g.Image) < 65 {
		g.Image = append(g.Image, patch)
		g.Delay = append(g.Delay, 1)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	if _, _, err := DecodeScreen(encode(), ScreenOptions{Threshold: 128}); err == nil {
		t.Error("65 frames were accepted")
	}
}
