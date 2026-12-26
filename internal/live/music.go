package live

import (
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"

	"ncm/internal/noir"
)

const (
	soundRate   = 16000
	soundWindow = 1024
	soundStep   = soundRate / 30
	bands       = 16
	lowestHz    = 60
	highestHz   = 7000
	quietest    = 0.002 // below this a sound counts as silence
	peakDecay   = 0.995
	barDecay    = 0.8
)

// followSound reads 16-bit mono samples and shows them as bars, low notes on the left.
func followSound(r io.Reader, show Show) error {
	window := make([]float64, soundWindow)
	step := make([]byte, soundStep*2)
	bars := make([]float64, bands)
	peak := quietest

	for {
		if _, err := io.ReadFull(r, step); err != nil {
			return err
		}

		copy(window, window[soundStep:])
		for i := range soundStep {
			sample := int16(binary.LittleEndian.Uint16(step[i*2:]))
			window[soundWindow-soundStep+i] = float64(sample) / math.MaxInt16
		}

		levels := spectrum(window)
		peak *= peakDecay
		for _, v := range levels {
			peak = max(peak, v, quietest)
		}
		for i, v := range levels {
			bars[i] = max(v/peak, bars[i]*barDecay)
		}

		show(barColors(bars))
	}
}

// spectrum returns the loudest tone in each band.
func spectrum(window []float64) [bands]float64 {
	wave := make([]complex128, len(window))
	for i, v := range window {
		hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(window)-1))
		wave[i] = complex(v*hann, 0)
	}
	tones := fourier(wave)

	var out [bands]float64
	first := lowestHz * len(window) / soundRate
	last := highestHz * len(window) / soundRate
	for i := first; i <= last; i++ {
		at := math.Log(float64(i)/float64(first)) / math.Log(float64(last)/float64(first))
		b := min(int(at*bands), bands-1)
		out[b] = max(out[b], 4*cmplx.Abs(tones[i])/float64(len(window)))
	}

	return out
}

// fourier needs a length that is a power of two.
func fourier(wave []complex128) []complex128 {
	n := len(wave)
	if n == 1 {
		return wave
	}

	even, odd := make([]complex128, n/2), make([]complex128, n/2)
	for i := range n / 2 {
		even[i], odd[i] = wave[i*2], wave[i*2+1]
	}
	even, odd = fourier(even), fourier(odd)

	out := make([]complex128, n)
	for i := range n / 2 {
		turned := cmplx.Rect(1, -2*math.Pi*float64(i)/float64(n)) * odd[i]
		out[i], out[i+n/2] = even[i]+turned, even[i]-turned
	}

	return out
}

func barColors(bars []float64) []noir.RGB {
	return paint(func(x float64, y float64) noir.RGB {
		bar := bars[min(int(x*float64(len(bars))), len(bars)-1)]
		if bar < quietest || 1-y > bar {
			return noir.RGB{}
		}

		return hue(x*0.8, 1)
	})
}
