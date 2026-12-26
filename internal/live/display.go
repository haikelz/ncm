package live

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"

	"ncm/internal/noir"

	"golang.org/x/image/font/basicfont"
)

// Display calls show until ctx ends or it cannot continue. Each picture wears the keyboard's
// storage, so Run must call show rarely.
type Display struct {
	Info
	Run func(ctx context.Context, show func(noir.Frame) error) error
}

func FindDisplay(id string) (Display, bool) {
	for _, d := range Displays {
		if d.ID == id {
			return d, true
		}
	}

	return Display{}, false
}

const (
	graphEvery = 10 * time.Minute
	graphSpan  = time.Hour
	graphTop   = 18
)

var cpuDisplay = Display{
	Info: Info{
		ID:   "cpu",
		Name: "CPU graph",
		Help: "Shows the last hour of CPU load. It changes every 10 minutes.",
	},
	Run: cpuGraph,
}

func cpuGraph(ctx context.Context, show func(noir.Frame) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	var g graph
	var shown time.Time
	var showErr error
	err := watchLoad(ctx, func(load float64) {
		now := time.Now()
		g.add(now, load)
		if showErr != nil || now.Sub(shown) < graphEvery {
			return
		}

		shown = now
		if showErr = show(g.frame()); showErr != nil {
			stop()
		}
	})
	if showErr != nil {
		return showErr
	}

	return err
}

// graph keeps the average load for each column of the display.
type graph struct {
	columns [noir.ScreenW]float64
	sum     float64
	count   int
	since   time.Time
}

func (g *graph) add(now time.Time, load float64) {
	if g.since.IsZero() {
		g.since = now
	}

	for now.Sub(g.since) >= graphSpan/noir.ScreenW {
		copy(g.columns[:], g.columns[1:])
		g.sum, g.count = 0, 0
		g.since = g.since.Add(graphSpan / noir.ScreenW)
	}

	g.sum += load
	g.count++
	g.columns[len(g.columns)-1] = g.sum / float64(g.count)
}

func (g *graph) frame() noir.Frame {
	img := newCanvas()
	drawLine(img, basicfont.Face7x13, 0, fmt.Sprintf("CPU %.0f%%", g.columns[len(g.columns)-1]*100))

	for x, load := range g.columns {
		height := int(math.Round(load * (noir.ScreenH - graphTop)))
		bar := image.Rect(x, noir.ScreenH-max(height, 1), x+1, noir.ScreenH)
		draw.Draw(img, bar, image.White, image.Point{}, draw.Src)
	}

	return noir.FrameFrom(img)
}

func newCanvas() *image.Gray {
	img := image.NewGray(image.Rect(0, 0, noir.ScreenW, noir.ScreenH))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)

	return img
}
