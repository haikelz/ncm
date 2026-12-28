package noir

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/bits"
	"slices"
	"strings"
)

// unknownPrefix comes before the bytes of an action or macro input that NCM has no name for, so
// that saving keeps what another program wrote.
const unknownPrefix = "Unknown:"

// Contents is what Memory holds, in the form the page edits. Keymap lists only the keys that
// differ from the factory. Colors is empty when every key is off.
type Contents struct {
	Keymap map[int]string
	Macros []Macro
	Colors map[int]RGB
}

// Contents takes the macros' names from known, because the keyboard stores none.
func (d *Device) Contents(m Memory, known []Macro) Contents {
	c := Contents{
		Keymap: map[int]string{},
		Macros: decodeMacros(m.Macros, known),
		Colors: map[int]RGB{},
	}

	lit := slices.ContainsFunc(m.Colors, func(b byte) bool { return b != 0 })
	for id, s := range d.slots {
		at := s.position * 3
		if b := binding(m.Keymap[at : at+3]); id != keyFn && b != binding(d.factory[at:at+3]) {
			c.Keymap[id] = formatAction(b, c.Macros)
		}
		if end := s.led*3 + 3; lit && end <= len(m.Colors) {
			c.Colors[id] = RGB(m.Colors[end-3 : end])
		}
	}

	return c
}

// formatAction is the reverse of parseAction.
func formatAction(b binding, macros []Macro) string {
	if name := bindingName(b); name != "" {
		return name
	}

	switch {
	case b[0] == bindKey && bits.OnesCount8(b[1]) == 1:
		if key := bindingName(binding{bindKey, 0, b[2]}); key != "" {
			return bindingName(binding{bindKey, b[1], 0}) + "+" + key
		}
	case b[0] == bindMacro && int(b[1]) < len(macros) && int(b[2]) < len(macroTriggers):
		return macroPrefix + macros[b[1]].Name + ":" + macroTriggers[b[2]]
	case b[0] == bindMacroN && int(b[1]) < len(macros) && b[2] > 0:
		return fmt.Sprintf("%s%s:x%d", macroPrefix, macros[b[1]].Name, b[2])
	}

	return unknownPrefix + hex.EncodeToString(b[:])
}

func bindingName(b binding) string {
	i := slices.IndexFunc(bindings, func(n namedBinding) bool { return n.Bytes == b })
	if i < 0 {
		return ""
	}

	return bindings[i].Name
}

// decodeMacros is the reverse of encodeMacros. Memory in any other form holds no macros that a
// key could run by name.
func decodeMacros(mem []byte, known []Macro) []Macro {
	if len(mem) < macroHeader || mem[0] != 0xaa || mem[1] != 0x55 {
		return nil
	}

	count := int(binary.LittleEndian.Uint16(mem[4:]))
	if macroHeader+2*count > len(mem) {
		return nil
	}

	macros := make([]Macro, count)
	for i := range macros {
		at := int(binary.LittleEndian.Uint16(mem[macroHeader+2*i:]))
		if at+4 > len(mem) {
			return nil
		}

		events := int(binary.LittleEndian.Uint16(mem[at:]))
		if at+4+4*events > len(mem) {
			return nil
		}

		macros[i].Events = make([]MacroEvent, events)
		for j := range events {
			macros[i].Events[j] = decodeEvent([4]byte(mem[at+4+4*j:]))
		}
	}
	nameMacros(macros, known)

	return macros
}

func decodeEvent(b [4]byte) MacroEvent {
	kind, code := b[2]&^macroDown, b[3]
	e := MacroEvent{
		Down:    b[2]&macroDown != 0,
		DelayMS: int(binary.LittleEndian.Uint16(b[:])),
	}

	switch kind {
	case macroMouse:
		for name, button := range mouseButtons {
			if button == code {
				e.Input = mousePrefix + name
			}
		}
	case macroModifier:
		e.Input = bindingName(binding{bindKey, code, 0})
	case macroKey:
		e.Input = bindingName(binding{bindKey, 0, code})
	}
	if e.Input == "" || code == 0 {
		e.Input = unknownPrefix + hex.EncodeToString([]byte{kind, code})
	}

	return e
}

// nameMacros gives a macro the name of the known one with the same events, or else a number.
func nameMacros(macros []Macro, known []Macro) {
	used := map[string]bool{}
	for _, k := range known {
		i := slices.IndexFunc(macros, func(m Macro) bool {
			return m.Name == "" && slices.Equal(m.Events, k.Events)
		})
		if i >= 0 && !used[k.Name] {
			macros[i].Name = k.Name
			used[k.Name] = true
		}
	}

	for i, n := 0, 1; i < len(macros); i++ {
		for macros[i].Name == "" {
			if name := fmt.Sprintf("Macro %d", n); !used[name] {
				macros[i].Name = name
			}
			n++
		}
	}
}

// parseUnknown returns the size bytes that follow unknownPrefix.
func parseUnknown(s string, size int) ([]byte, bool) {
	digits, ok := strings.CutPrefix(s, unknownPrefix)
	if !ok {
		return nil, false
	}

	b, err := hex.DecodeString(digits)

	return b, err == nil && len(b) == size
}

// WithoutUnknown drops the actions that make sense only on the keyboard they came from.
func WithoutUnknown(actions map[int]string) map[int]string {
	out := map[int]string{}
	for id, a := range actions {
		if !strings.HasPrefix(a, unknownPrefix) {
			out[id] = a
		}
	}

	return out
}
