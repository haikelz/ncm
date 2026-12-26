// Package live turns what happens on the computer into colors for the keys.
package live

import (
	"context"
	"math"
	"time"

	"ncm/internal/noir"
)

// Show takes one color for each key in noir.Keys. Nil gives the keys back to the saved effect.
type Show func(colors []noir.RGB)

// Info describes something that lights or the display can follow.
type Info struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Help string `json:"help"`
}

// Source calls show until ctx ends or it cannot continue.
type Source struct {
	Info
	Run func(ctx context.Context, show Show) error
}

func Find(id string) (Source, bool) {
	for _, s := range Sources {
		if s.ID == id {
			return s, true
		}
	}

	return Source{}, false
}

const (
	boardLeft   = 88
	boardTop    = 16
	boardWidth  = 497
	boardHeight = 190
)

// paint asks for the color at the middle of each key. x and y go from 0 to 1, from the top left.
func paint(color func(x float64, y float64) noir.RGB) []noir.RGB {
	out := make([]noir.RGB, len(noir.Keys))
	for i, k := range noir.Keys {
		x := (float64(k.X) + float64(k.W)/2 - boardLeft) / boardWidth
		y := (float64(k.Y) + float64(k.H)/2 - boardTop) / boardHeight
		out[i] = color(x, y)
	}

	return out
}

// hue returns a full color. 0 is red, 1/3 green and 2/3 blue.
func hue(h float64, brightness float64) noir.RGB {
	channel := func(shift float64) uint8 {
		_, at := math.Modf(h + shift)
		v := math.Abs(at*6-3) - 1

		return uint8(255 * brightness * min(max(v, 0), 1))
	}

	return noir.RGB{channel(0), channel(2.0 / 3), channel(1.0 / 3)}
}

const (
	loadEvery = 500 * time.Millisecond
	dim       = 0.06
)

var cpuSource = Source{
	Info: Info{
		ID:   "cpu",
		Name: "CPU load",
		Help: "Keys fill from the left as your computer works harder.",
	},
	Run: cpu,
}

func cpu(ctx context.Context, show Show) error {
	return watchLoad(ctx, func(load float64) { show(loadColors(load)) })
}

// loadColors fills the keys from the left, from green to red.
func loadColors(load float64) []noir.RGB {
	return paint(func(x float64, _ float64) noir.RGB {
		brightness := 1.0
		if x > load {
			brightness = dim
		}

		return hue((1-x)/3, brightness)
	})
}
