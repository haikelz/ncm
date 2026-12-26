package live

import (
	"image"
	"strings"

	"ncm/internal/noir"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// drawLine writes text with its top at y and returns where the next line starts.
func drawLine(
	img *image.Gray,
	face font.Face,
	y int,
	text string,
) int {
	m := face.Metrics()
	d := font.Drawer{
		Dst:  img,
		Src:  image.White,
		Face: face,
		Dot:  fixed.P(0, y+m.Ascent.Ceil()),
	}
	d.DrawString(text)

	return y + m.Ascent.Ceil() + m.Descent.Ceil()
}

// wrap breaks text into lines that fit the display. It breaks between words where it can, and
// anywhere for scripts without spaces. Text past the last line ends in dots.
func wrap(face font.Face, text string, lines int) []string {
	fits := func(s string) bool {
		return font.MeasureString(face, s).Ceil() <= noir.ScreenW
	}

	var out []string
	rest := []rune(strings.TrimSpace(text))
	for len(rest) > 0 && len(out) < lines {
		n := 1
		for n < len(rest) && fits(string(rest[:n+1])) {
			n++
		}

		last := len(out) == lines-1
		if n < len(rest) && last {
			for n > 0 && !fits(string(rest[:n])+"...") {
				n--
			}

			return append(out, string(rest[:n])+"...")
		}
		if n < len(rest) && rest[n] != ' ' {
			if space := strings.LastIndex(string(rest[:n]), " "); space > 0 {
				n = len([]rune(string(rest[:n])[:space]))
			}
		}

		out = append(out, strings.TrimSpace(string(rest[:n])))
		rest = []rune(strings.TrimSpace(string(rest[n:])))
	}

	return out
}
