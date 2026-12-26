package noir

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
)

const (
	ScreenW = 128
	ScreenH = 64
	// MaxFrames is the most frames a packet's 16-bit offset can address. The Windows app
	// accepts 128, but its frames past 64 wrap around and overwrite the first ones.
	MaxFrames = 1 << 16 / frameLen

	frameLen       = ScreenW * ScreenH / 8
	maxImagePixels = 100_000_000
	// maxSamples limits how many pixels per direction average reads for one display pixel.
	maxSamples = 16
)

// Frame is one image: columns from left to right, 8 bytes per column from top to bottom,
// with the highest bit of each byte at the top.
type Frame [frameLen]byte

func (f *Frame) Set(x, y int)     { f[x*8+y/8] |= 0x80 >> (y % 8) }
func (f *Frame) At(x, y int) bool { return f[x*8+y/8]&(0x80>>(y%8)) != 0 }

// Fit says how a picture that is not twice as wide as it is high gets the display's shape.
type Fit string

const (
	FitFill    Fit = "fill"    // cover the display and cut off what sticks out; the default
	FitStretch Fit = "stretch" // cover the display and distort the picture
	FitWhole   Fit = "whole"   // show all of the picture, with black bars
)

// MaxZoom keeps an area large enough to still be a picture.
const MaxZoom = 8

// Area is the part of a picture that FitFill shows. X and Y are its center as a share of the
// picture's width and height. At zoom 1 it is as large as the picture allows. The zero value is
// the middle at zoom 1.
type Area struct{ X, Y, Zoom float64 }

// in returns the area's rectangle, which has the display's shape and never leaves the picture.
func (a Area) in(b image.Rectangle) image.Rectangle {
	if a == (Area{}) {
		a = Area{0.5, 0.5, 1}
	}
	w := max(1, int(min(float64(b.Dx()), float64(b.Dy()*ScreenW/ScreenH))/a.Zoom))
	h := max(1, int(min(float64(b.Dy()), float64(b.Dx()*ScreenH/ScreenW))/a.Zoom))
	x := min(max(0, int(a.X*float64(b.Dx())-float64(w)/2)), b.Dx()-w)
	y := min(max(0, int(a.Y*float64(b.Dy())-float64(h)/2)), b.Dy()-h)
	return image.Rect(0, 0, w, h).Add(b.Min).Add(image.Pt(x, y))
}

type ScreenOptions struct {
	Fit       Fit
	Area      Area
	Threshold int // 1 to 255: pixels at least this bright are lit
	Invert    bool
	Dither    bool
}

// DecodeScreen turns a PNG, JPEG or GIF into frames of the display's size. The second
// result is the GIF's average time per frame in ms, or 0 for a still image.
func DecodeScreen(data []byte, o ScreenOptions) ([]Frame, int, error) {
	if o.Threshold < 1 || o.Threshold > 255 {
		return nil, 0, fmt.Errorf("threshold goes from 1 to 255")
	}
	switch o.Fit {
	case "", FitFill, FitStretch, FitWhole:
	default:
		return nil, 0, fmt.Errorf("fit is fill, stretch or whole, not %q", o.Fit)
	}
	// Written so that NaN fails too.
	if a := o.Area; a != (Area{}) && !(a.Zoom >= 1 && a.Zoom <= MaxZoom && a.X >= 0 && a.X <= 1 && a.Y >= 0 && a.Y <= 1) {
		return nil, 0, fmt.Errorf("area %+v: zoom goes from 1 to %d, x and y from 0 to 1", a, MaxZoom)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("read image: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxImagePixels/cfg.Height {
		return nil, 0, fmt.Errorf("image is %d×%d; the limit is %d million pixels", cfg.Width, cfg.Height, maxImagePixels/1_000_000)
	}
	if format != "gif" {
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, 0, fmt.Errorf("read image: %w", err)
		}
		return []Frame{render(img, o)}, 0, nil
	}
	return decodeGIF(bytes.NewReader(data), o)
}

func decodeGIF(r io.Reader, o ScreenOptions) ([]Frame, int, error) {
	g, err := gif.DecodeAll(r)
	if err != nil {
		return nil, 0, fmt.Errorf("read GIF: %w", err)
	}
	if len(g.Image) > MaxFrames {
		return nil, 0, fmt.Errorf("GIF has %d frames; the keyboard holds %d", len(g.Image), MaxFrames)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
	var frames []Frame
	total := 0
	for i, img := range g.Image {
		before := bytes.Clone(canvas.Pix)
		draw.Draw(canvas, img.Bounds(), img, img.Bounds().Min, draw.Over)
		frames = append(frames, render(canvas, o))
		total += g.Delay[i] * 10
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(canvas, img.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, before)
		}
	}
	if len(frames) == 1 {
		return frames, 0, nil
	}
	return frames, total / len(frames), nil
}

func render(img image.Image, o ScreenOptions) Frame {
	b := img.Bounds()
	w, h := ScreenW, ScreenH
	switch o.Fit {
	case FitStretch:
	case FitWhole:
		if h = max(1, b.Dy()*ScreenW/b.Dx()); h > ScreenH {
			w, h = max(1, b.Dx()*ScreenH/b.Dy()), ScreenH
		}
	default:
		b = o.Area.in(b)
	}
	left, top := (ScreenW-w)/2, (ScreenH-h)/2
	var lum [ScreenH][ScreenW]int
	for y := range h {
		for x := range w {
			v := average(img, image.Rect(
				b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h, b.Min.X+(x+1)*b.Dx()/w, b.Min.Y+(y+1)*b.Dy()/h))
			if o.Invert {
				v = 255 - v
			}
			lum[top+y][left+x] = v
		}
	}
	var f Frame
	for y := top; y < top+h; y++ {
		for x := left; x < left+w; x++ {
			diff := lum[y][x]
			if diff >= o.Threshold {
				f.Set(x, y)
				diff -= 255
			}
			if !o.Dither {
				continue
			}
			for _, d := range [...]struct{ dx, dy, part int }{{1, 0, 7}, {-1, 1, 3}, {0, 1, 5}, {1, 1, 1}} {
				if nx, ny := x+d.dx, y+d.dy; nx >= left && nx < left+w && ny < top+h {
					lum[ny][nx] += diff * d.part / 16
				}
			}
		}
	}
	return f
}

// average returns the mean brightness of an area over black. An area smaller than a pixel,
// from enlarging a small image, uses the pixel it falls in.
func average(img image.Image, r image.Rectangle) int {
	r.Max.X, r.Max.Y = max(r.Max.X, r.Min.X+1), max(r.Max.Y, r.Min.Y+1)
	dx, dy := (r.Dx()+maxSamples-1)/maxSamples, (r.Dy()+maxSamples-1)/maxSamples
	sum, n := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y += dy {
		for x := r.Min.X; x < r.Max.X; x += dx {
			sum += int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y)
			n++
		}
	}
	return sum / n
}
