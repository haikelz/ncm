package live

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"ncm/internal/noir"
)

// litKeys plays a tone to followSound and returns the average position of the lit keys, from 0
// at the left to 1 at the right.
func litKeys(t *testing.T, hz float64, volume float64) (x float64, lit int) {
	t.Helper()

	var sound bytes.Buffer
	for i := range soundRate {
		v := volume * math.Sin(2*math.Pi*hz*float64(i)/soundRate)
		if err := binary.Write(&sound, binary.LittleEndian, int16(v*math.MaxInt16)); err != nil {
			t.Fatal(err)
		}
	}

	var last []noir.RGB
	_ = followSound(&sound, func(colors []noir.RGB) { last = colors })

	for i, c := range last {
		if c != (noir.RGB{}) {
			x += (float64(noir.Keys[i].X) - 88) / 497
			lit++
		}
	}

	return x / max(float64(lit), 1), lit
}

func TestMusicPutsLowNotesOnTheLeft(t *testing.T) {
	low, lowLit := litKeys(t, 60, 0.5)
	middle, middleLit := litKeys(t, 650, 0.5)
	high, highLit := litKeys(t, 6800, 0.5)

	if lowLit == 0 || middleLit == 0 || highLit == 0 {
		t.Fatalf("lit keys: %d, %d, %d", lowLit, middleLit, highLit)
	}
	if low > 0.2 || middle < 0.35 || middle > 0.65 || high < 0.8 {
		t.Errorf("60 Hz is at %.2f, 650 Hz at %.2f, 6800 Hz at %.2f", low, middle, high)
	}
}

func TestSilenceKeepsKeysDark(t *testing.T) {
	if _, lit := litKeys(t, 440, 0); lit != 0 {
		t.Errorf("%d keys are lit", lit)
	}
	if _, lit := litKeys(t, 440, 0.02); lit == 0 {
		t.Error("quiet music lights no key")
	}
}

func TestLoadFillsFromTheLeft(t *testing.T) {
	bright := func(load float64) int {
		n := 0
		for _, c := range loadColors(load) {
			if max(c[0], c[1], c[2]) > 100 {
				n++
			}
		}

		return n
	}

	if bright(0) != 0 || bright(1) != len(noir.Keys) {
		t.Errorf("idle lights %d keys, full load %d", bright(0), bright(1))
	}

	half := loadColors(0.5)
	esc, right := half[0], half[len(half)-1]
	if esc[1] < 200 || right[1] > 20 || right[0] > 20 {
		t.Errorf("at half load Esc is %v and Right is %v", esc, right)
	}
}
