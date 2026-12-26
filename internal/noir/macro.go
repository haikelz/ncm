package noir

import (
	"encoding/binary"
	"fmt"
	"strings"
)

type Macro struct {
	Name   string       `json:"name"`
	Events []MacroEvent `json:"events"`
}

// MacroEvent presses or releases one key or mouse button. Input is a key name such as "A" or
// "LCtrl", or "Mouse:left". DelayMS is the delay stored with the event.
type MacroEvent struct {
	Input   string `json:"input"`
	Down    bool   `json:"down"`
	DelayMS int    `json:"delayMs"`
}

const (
	macroMouse    = 1
	macroModifier = 9
	macroKey      = 10
	macroDown     = 0x80
	macroHeader   = 16
	macroBlock    = 128
)

var mouseButtons = map[string]byte{"left": 1, "right": 2, "middle": 4, "back": 8, "forward": 16}

func (e MacroEvent) encode() ([4]byte, error) {
	if e.DelayMS < 0 || e.DelayMS > 0xffff {
		return [4]byte{}, fmt.Errorf("delay %d ms is outside 0 to 65535", e.DelayMS)
	}
	var kind, code byte
	if name, ok := strings.CutPrefix(e.Input, "Mouse:"); ok {
		kind, code = macroMouse, mouseButtons[name]
	} else if b, ok := lookupBinding(e.Input); ok && b.Bytes[0] == bindKey {
		if kind, code = macroKey, b.Bytes[2]; code == 0 {
			kind, code = macroModifier, b.Bytes[1]
		}
	}
	if code == 0 {
		return [4]byte{}, fmt.Errorf("a macro cannot contain %q", e.Input)
	}
	if e.Down {
		kind |= macroDown
	}
	return [4]byte{byte(e.DelayMS), byte(e.DelayMS >> 8), kind, code}, nil
}

// encodeMacros builds the whole macro memory: a header, a table with the offset of each
// macro, then each macro as an event count, two unused bytes and its events.
func encodeMacros(macros []Macro, capacity int) ([]byte, error) {
	if len(macros) > 0xff {
		return nil, fmt.Errorf("%d macros do not fit", len(macros))
	}
	size := macroHeader + 2*len(macros)
	names := map[string]bool{}
	for _, m := range macros {
		if m.Name == "" || strings.Contains(m.Name, ":") || names[m.Name] {
			return nil, fmt.Errorf("macro name %q must be unique, not empty, and without a colon", m.Name)
		}
		names[m.Name] = true
		size += 4 + 4*len(m.Events)
	}
	if size > capacity {
		return nil, fmt.Errorf("macros need %d bytes; the keyboard has %d", size, capacity)
	}
	out := make([]byte, macroHeader, size)
	out[0], out[1] = 0xaa, 0x55
	binary.LittleEndian.PutUint16(out[2:], uint16(size))
	binary.LittleEndian.PutUint16(out[4:], uint16(len(macros)))
	at := macroHeader + 2*len(macros)
	for _, m := range macros {
		out = binary.LittleEndian.AppendUint16(out, uint16(at))
		at += 4 + 4*len(m.Events)
	}
	for _, m := range macros {
		out = binary.LittleEndian.AppendUint16(out, uint16(len(m.Events)))
		out = append(out, 0, 0)
		for i, e := range m.Events {
			b, err := e.encode()
			if err != nil {
				return nil, fmt.Errorf("macro %q, event %d: %w", m.Name, i+1, err)
			}
			out = append(out, b[:]...)
		}
	}
	return out, nil
}
