package noir

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"slices"
)

const (
	ScreenW = 128
	ScreenH = 64
	// MaxFrames is the most frames a packet's 16-bit offset can address. The Windows app
	// accepts 128, but its frames past 64 wrap around and overwrite the first ones.
	MaxFrames = 1 << 16 / frameLen

	frameLen       = ScreenW * ScreenH / 8
	maxImagePixels = 100_000_000
	maxSamples     = 16 // pixels per direction that average reads for one display pixel
)

var errNotPicture = Refuse("NCM cannot read this picture; use a PNG, JPEG or GIF")

// Frame is one image: columns from left to right, 8 bytes per column from top to bottom,
// with the highest bit of each byte at the top.
type Frame [frameLen]byte

func (f *Frame) Set(x, y int) {
	f[x*8+y/8] |= 0x80 >> (y % 8)
}

func (f *Frame) At(x, y int) bool {
	return f[x*8+y/8]&(0x80>>(y%8)) != 0
}

// FrameFrom takes a picture of the display's size and lights its brighter half.
func FrameFrom(img *image.Gray) Frame {
	var f Frame
	for y := range ScreenH {
		for x := range ScreenW {
			if img.GrayAt(x, y).Y >= 128 {
				f.Set(x, y)
			}
		}
	}

	return f
}

// Fit says how a picture that is not twice as wide as it is high gets the display's shape.
type Fit string

const (
	FitFill    Fit = "fill"    // cover the display and cut off what sticks out; the default
	FitStretch Fit = "stretch" // cover the display and distort the picture
	FitWhole   Fit = "whole"   // show all of the picture, with black bars
)

const MaxZoom = 8

// Area is the part of a picture that FitFill shows. X and Y are its center as a share of the
// picture's width and height. At zoom 1 it is as large as the picture allows. The zero value is
// the middle at zoom 1.
type Area struct {
	X    float64
	Y    float64
	Zoom float64
}

// in returns the area's rectangle, which has the display's shape and never leaves the picture.
func (a Area) in(b image.Rectangle) image.Rectangle {
	if a == (Area{}) {
		a = Area{X: 0.5, Y: 0.5, Zoom: 1}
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

func (o ScreenOptions) check() error {
	if o.Threshold < 1 || o.Threshold > 255 {
		return Refuse("threshold goes from 1 to 255")
	}
	if !slices.Contains([]Fit{"", FitFill, FitStretch, FitWhole}, o.Fit) {
		return Refuse("fit is fill, stretch or whole, not %q", o.Fit)
	}
	if o.Area != (Area{}) && !o.Area.valid() {
		return Refuse("the picture area is outside the picture; zoom goes from 1 to %d", MaxZoom)
	}

	return nil
}

// valid is false for NaN, because every comparison with it is.
func (a Area) valid() bool {
	return a.Zoom >= 1 && a.Zoom <= MaxZoom &&
		a.X >= 0 && a.X <= 1 &&
		a.Y >= 0 && a.Y <= 1
}

// DecodeScreen turns a PNG, JPEG or GIF into frames of the display's size. The second
// result is the GIF's average time per frame in ms, or 0 for a still image.
func DecodeScreen(data []byte, o ScreenOptions) ([]Frame, int, error) {
	if err := o.check(); err != nil {
		return nil, 0, err
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, errNotPicture
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxImagePixels/cfg.Height {
		return nil, 0, Refuse(
			"the picture is %d×%d; the limit is %d million pixels",
			cfg.Width,
			cfg.Height,
			maxImagePixels/1_000_000,
		)
	}

	if format == "gif" {
		return decodeGIF(bytes.NewReader(data), o)
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, errNotPicture
	}

	return []Frame{render(img, o)}, 0, nil
}

func decodeGIF(r io.Reader, o ScreenOptions) ([]Frame, int, error) {
	g, err := gif.DecodeAll(r)
	if err != nil {
		return nil, 0, errNotPicture
	}
	if len(g.Image) > MaxFrames {
		return nil, 0, Refuse("the GIF has %d frames; the keyboard holds %d", len(g.Image), MaxFrames)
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

type brightness [ScreenH][ScreenW]int

func render(img image.Image, o ScreenOptions) Frame {
	from, to := o.place(img.Bounds())

	var lum brightness
	for y := range to.Dy() {
		for x := range to.Dx() {
			v := average(img, image.Rect(
				from.Min.X+x*from.Dx()/to.Dx(),
				from.Min.Y+y*from.Dy()/to.Dy(),
				from.Min.X+(x+1)*from.Dx()/to.Dx(),
				from.Min.Y+(y+1)*from.Dy()/to.Dy(),
			))
			if o.Invert {
				v = 255 - v
			}

			lum[to.Min.Y+y][to.Min.X+x] = v
		}
	}

	return lum.frame(to, o)
}

// place returns the part of a picture to show and where it goes on the display.
func (o ScreenOptions) place(picture image.Rectangle) (from image.Rectangle, to image.Rectangle) {
	display := image.Rect(0, 0, ScreenW, ScreenH)

	switch o.Fit {
	case FitStretch:
		return picture, display
	case FitWhole:
		w, h := ScreenW, max(1, picture.Dy()*ScreenW/picture.Dx())
		if h > ScreenH {
			w, h = max(1, picture.Dx()*ScreenH/picture.Dy()), ScreenH
		}

		corner := image.Pt((ScreenW-w)/2, (ScreenH-h)/2)

		return picture, image.Rect(0, 0, w, h).Add(corner)
	default:
		return o.Area.in(picture), display
	}
}

// frame lights the pixels inside r. Dithering is Floyd-Steinberg: it passes the brightness a
// pixel gained or lost on to its neighbors.
func (lum *brightness) frame(r image.Rectangle, o ScreenOptions) Frame {
	spread := []struct {
		to    image.Point
		share int
	}{
		{to: image.Pt(1, 0), share: 7},
		{to: image.Pt(-1, 1), share: 3},
		{to: image.Pt(0, 1), share: 5},
		{to: image.Pt(1, 1), share: 1},
	}

	var f Frame
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			diff := lum[y][x]
			if diff >= o.Threshold {
				f.Set(x, y)
				diff -= 255
			}
			if !o.Dither {
				continue
			}

			for _, s := range spread {
				if p := image.Pt(x, y).Add(s.to); p.In(r) {
					lum[p.Y][p.X] += diff * s.share / 16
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
