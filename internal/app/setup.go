package app

import (
	"context"
	"encoding/json"
	"fmt"

	"ncm/internal/noir"
)

const setupFormat = 1

// Setup is the part of a keyboard's memory that makes sense on another person's Timeless82.
type Setup struct {
	Format int              `json:"timeless82Setup"`
	Lights Lights           `json:"lights"`
	Colors map[int]noir.RGB `json:"colors"`
	Keymap map[int]string   `json:"keymap"`
	Macros []noir.Macro     `json:"macros"`
}

type Lights struct {
	Mode       uint8    `json:"mode"`
	Brightness uint8    `json:"brightness"`
	Speed      uint8    `json:"speed"`
	Direction  uint8    `json:"direction"`
	Rainbow    bool     `json:"rainbow"`
	Color      noir.RGB `json:"color"`
}

// Setup returns the keyboard's setup as a file.
func (a *App) Setup(ctx context.Context) ([]byte, error) {
	var setup Setup

	err := a.read(ctx, func(d *noir.Device) error {
		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		memory, err := d.ReadMemory(ctx)
		if err != nil {
			return err
		}

		now := d.Contents(memory, a.state.Macros)
		setup = Setup{
			Format: setupFormat,
			Lights: Lights{
				Mode:       s.Mode,
				Brightness: s.Brightness,
				Speed:      s.Speed,
				Direction:  s.Direction,
				Rainbow:    s.Rainbow,
				Color:      s.Color,
			},
			Colors: now.Colors,
			Keymap: noir.WithoutUnknown(now.Keymap),
			Macros: now.Macros,
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	b, err := json.MarshalIndent(setup, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("write setup: %w", err)
	}

	return b, nil
}

// UseSetup replaces the lights, colors, keymap and macros with those of a file. It always saves a
// backup first, because the file may be from someone else.
func (a *App) UseSetup(ctx context.Context, file []byte) error {
	var setup Setup
	if err := json.Unmarshal(file, &setup); err != nil || setup.Format == 0 {
		return noir.Refuse("this file is not an NCM setup")
	}
	if setup.Format != setupFormat {
		return noir.Refuse("this setup is from a newer NCM; update NCM to use it")
	}
	if err := setup.check(); err != nil {
		return err
	}

	a.mu.Lock()
	a.backedUp = false
	a.mu.Unlock()

	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		s.Mode = setup.Lights.Mode
		s.Brightness = setup.Lights.Brightness
		s.Speed = setup.Lights.Speed
		s.Direction = setup.Lights.Direction
		s.Rainbow = setup.Lights.Rainbow
		s.Color = setup.Lights.Color

		// Settings and macros come first, because only the keyboard can tell whether they fit.
		if err := d.CheckMacros(setup.Macros); err != nil {
			return err
		}
		if err := d.SetSettings(ctx, s); err != nil {
			return err
		}
		if err := d.SetMacros(ctx, setup.Macros); err != nil {
			return err
		}
		if err := d.SetKeymap(ctx, setup.Keymap, setup.Macros); err != nil {
			return err
		}
		if err := d.SetColors(ctx, setup.Colors); err != nil {
			return err
		}

		next.Macros = setup.Macros
		next.Keymap = setup.Keymap
		next.Colors = withColors(next.Colors, s.ColorSlot, setup.Colors)

		return nil
	})
}

func (s Setup) check() error {
	if len(noir.WithoutUnknown(s.Keymap)) != len(s.Keymap) {
		return noir.Refuse("this setup has a key action that NCM does not know")
	}
	if err := noir.CheckKeymap(s.Keymap, s.Macros); err != nil {
		return err
	}

	return noir.CheckColors(s.Colors)
}
