package live

import (
	"context"
	"fmt"
	"image"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"ncm/internal/noir"

	"github.com/godbus/dbus/v5"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

var Displays = []Display{
	{
		Info: Info{
			ID:   "song",
			Name: "Song title",
			Help: "Shows the song that plays, from most music apps and browsers. It changes with each song.",
		},
		Run: songTitle,
	},
	cpuDisplay,
}

const (
	songCheck  = 5 * time.Second
	titleSize  = 17
	artistSize = 13
	titleLines = 2
)

type song struct {
	title  string
	artist string
}

// songTitle waits until a song has played for one more check, so skipping through songs does
// not wear the keyboard's storage.
func songTitle(ctx context.Context, show func(noir.Frame) error) error {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("read song title: %w", err)
	}
	defer func() { _ = conn.Close() }()

	tick := time.NewTicker(songCheck)
	defer tick.Stop()

	var before, shown song
	for {
		now, err := playing(ctx, conn)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if now != (song{}) && now == before && now != shown {
			if err := show(now.frame()); err != nil {
				return err
			}
			shown = now
		}
		before = now

		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// playing returns nothing when no app plays. An app that quits between two calls is skipped.
func playing(ctx context.Context, conn *dbus.Conn) (song, error) {
	var names []string
	if err := conn.BusObject().
		CallWithContext(ctx, "org.freedesktop.DBus.ListNames", 0).
		Store(&names); err != nil {
		return song{}, fmt.Errorf("read song title: %w", err)
	}

	for _, name := range names {
		if !strings.HasPrefix(name, "org.mpris.MediaPlayer2.") {
			continue
		}

		var player map[string]dbus.Variant
		if err := conn.Object(name, "/org/mpris/MediaPlayer2").
			CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", 0, "org.mpris.MediaPlayer2.Player").
			Store(&player); err != nil {
			continue
		}
		if status, _ := player["PlaybackStatus"].Value().(string); status != "Playing" {
			continue
		}

		about, _ := player["Metadata"].Value().(map[string]dbus.Variant)
		title, _ := about["xesam:title"].Value().(string)
		artists, _ := about["xesam:artist"].Value().([]string)
		if title != "" {
			return song{title: title, artist: strings.Join(artists, ", ")}, nil
		}
	}

	return song{}, nil
}

func (s song) frame() noir.Frame {
	img := newCanvas()

	y := 0
	title := systemFont(s.title, titleSize)
	for _, line := range wrap(title, s.title, titleLines) {
		y = drawLine(img, title, y, line)
	}

	artist := systemFont(s.artist, artistSize)
	m := artist.Metrics()
	for _, line := range wrap(artist, s.artist, 1) {
		drawLine(img, artist, noir.ScreenH-m.Ascent.Ceil()-m.Descent.Ceil(), line)
	}

	return noir.FrameFrom(img.SubImage(image.Rect(0, 0, noir.ScreenW, noir.ScreenH)).(*image.Gray))
}

// systemFont asks fontconfig for a font that has the text's characters. The built-in font
// covers only ASCII.
func systemFont(text string, size float64) font.Face {
	var codes []string
	for _, r := range text {
		codes = append(codes, strconv.FormatInt(int64(r), 16))
	}

	found, err := exec.Command("fc-match", "-f", "%{index} %{file}", "sans:charset="+strings.Join(codes, " ")).Output()
	if err != nil {
		return basicfont.Face7x13
	}

	index, path, _ := strings.Cut(string(found), " ")
	n, err := strconv.Atoi(index)
	if err != nil {
		return basicfont.Face7x13
	}

	face, err := loadFont(path, n&0xffff, size)
	if err != nil {
		return basicfont.Face7x13
	}

	return face
}

func loadFont(path string, index int, size float64) (font.Face, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	fonts, err := sfnt.ParseCollection(b)
	if err != nil {
		return nil, err
	}

	f, err := fonts.Font(index)
	if err != nil {
		return nil, err
	}

	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}
