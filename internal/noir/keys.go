package noir

import (
	"slices"
	"strconv"
	"strings"
)

// binding is the three bytes the keyboard stores for one key.
type binding [3]byte

const (
	bindKey     = 0x20 // modifier bit, HID usage
	bindMedia   = 0x30 // consumer usage, low byte first
	bindSystem  = 0x40
	bindMacro   = 0x70 // macro number, trigger
	bindMacroN  = 0x71 // macro number, repeat count
	bindFn      = 0xa0
	keyFn       = 110
	ActionNone  = "None"
	macroPrefix = "Macro:"

	groupModifiers = "Modifiers"
)

// Key is one physical key. ID is the index the Windows app uses; X, Y, W and H come from its
// layout file. Default identifies the key in the factory table the keyboard reports.
type Key struct {
	ID      int    `json:"id"`
	Label   string `json:"label"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Default string `json:"default"`
}

var Keys = buildKeys()

type namedBinding struct {
	Name  string
	Group string
	Bytes binding
}

var bindings = buildBindings()

func buildBindings() []namedBinding {
	var out []namedBinding

	add := func(group string, kind byte, names string, codes ...byte) {
		for i, n := range strings.Fields(names) {
			b := binding{kind, 0, codes[i]}
			if kind != bindKey {
				b = binding{kind, codes[i*2], codes[i*2+1]}
			}

			out = append(out, namedBinding{Name: n, Group: group, Bytes: b})
		}
	}

	run := func(group, names string, first byte) {
		for i, n := range strings.Fields(names) {
			out = append(out, namedBinding{Name: n, Group: group, Bytes: binding{bindKey, 0, first + byte(i)}})
		}
	}

	for i, n := range modifierNames {
		out = append(out, namedBinding{Name: n, Group: groupModifiers, Bytes: binding{bindKey, 1 << i, 0}})
	}

	run("Letters", "A B C D E F G H I J K L M N O P Q R S T U V W X Y Z", 0x04)
	run("Numbers", "1 2 3 4 5 6 7 8 9 0", 0x1e)
	run("Editing", "Enter Esc Backspace Tab Space", 0x28)
	run("Symbols", "Minus Equal LeftBracket RightBracket Backslash", 0x2d)
	run("Symbols", "Semicolon Quote Backquote Comma Period Slash", 0x33)
	run("Editing", "CapsLock", 0x39)
	run("Function", "F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 F11 F12", 0x3a)
	run("Navigation", "PrintScreen ScrollLock Pause Insert Home PageUp Delete End PageDown Right Left Down Up", 0x46)
	run("Numpad", "NumLock NumDivide NumMultiply NumSubtract NumAdd NumEnter Num1 Num2 Num3 Num4 Num5 Num6 Num7 Num8 Num9 Num0 NumDecimal", 0x53)
	run("Editing", "Menu", 0x65)
	add("Media", bindMedia, "PlayPause Stop Previous Next VolumeDown VolumeUp Mute MediaPlayer Computer Calculator Mail BrowserHome BrowserSearch BrowserBack BrowserForward BrowserRefresh BrowserStop BrowserFavorites",
		0xcd, 0, 0xb7, 0, 0xb6, 0, 0xb5, 0, 0xea, 0, 0xe9, 0, 0xe2, 0, 0x83, 1, 0x94, 1, 0x92, 1, 0x8a, 1,
		0x23, 2, 0x21, 2, 0x24, 2, 0x25, 2, 0x27, 2, 0x26, 2, 0x2a, 2)
	add("System", bindSystem, "Power Sleep Wake", 1, 0, 2, 0, 4, 0)

	return append(
		out,
		namedBinding{Name: "Fn", Group: "System", Bytes: binding{bindFn, 1, 0}},
		namedBinding{Name: ActionNone, Group: "System", Bytes: binding{bindKey, 0, 0}},
	)
}

var modifierNames = []string{"LCtrl", "LShift", "LAlt", "LWin", "RCtrl", "RShift", "RAlt", "RWin"}

func lookupBinding(name string) (namedBinding, bool) {
	for _, b := range bindings {
		if strings.EqualFold(b.Name, name) {
			return b, true
		}
	}

	return namedBinding{}, false
}

type ActionGroup struct {
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

func ActionGroups() []ActionGroup {
	var out []ActionGroup
	at := map[string]int{}
	for _, b := range bindings {
		i, ok := at[b.Group]
		if !ok {
			i = len(out)
			at[b.Group] = i
			out = append(out, ActionGroup{Name: b.Group})
		}

		out[i].Actions = append(out[i].Actions, b.Name)
	}

	return out
}

var macroTriggers = []string{"normal", "until-release", "while-pressed", "release-stop"}

// parseAction turns "A", "LCtrl+C", "VolumeUp", "None" or "Macro:Name:trigger" into bytes.
// A macro trigger is one of macroTriggers or a repeat count such as "x3".
func parseAction(s string, macros []Macro) (binding, error) {
	if raw, ok := parseUnknown(s, len(binding{})); ok {
		return binding(raw), nil
	}
	if macro, ok := strings.CutPrefix(s, macroPrefix); ok {
		return parseMacroAction(macro, macros)
	}
	if mod, key, ok := strings.Cut(s, "+"); ok {
		return parseShortcut(mod, key)
	}

	b, ok := lookupBinding(s)
	if !ok {
		return binding{}, Refuse("unknown action %q", s)
	}

	return b.Bytes, nil
}

func parseShortcut(mod string, key string) (binding, error) {
	m, okM := lookupBinding(mod)
	k, okK := lookupBinding(key)
	if !okM || !okK || m.Group != groupModifiers || k.Bytes[0] != bindKey || k.Bytes[2] == 0 {
		return binding{}, Refuse("%q is not a modifier plus a key, such as LCtrl+C", mod+"+"+key)
	}

	return binding{bindKey, m.Bytes[1], k.Bytes[2]}, nil
}

func parseMacroAction(s string, macros []Macro) (binding, error) {
	name, trigger, _ := strings.Cut(s, ":")
	i := slices.IndexFunc(macros, func(m Macro) bool { return m.Name == name })
	if i < 0 {
		return binding{}, Refuse("a key uses macro %q, which is not saved", name)
	}

	if n, ok := strings.CutPrefix(trigger, "x"); ok {
		count, err := strconv.ParseUint(n, 10, 8)
		if err != nil || count == 0 {
			return binding{}, Refuse("macro %q must repeat 1 to 255 times", name)
		}

		return binding{bindMacroN, byte(i), byte(count)}, nil
	}

	if trigger == "" {
		return binding{bindMacro, byte(i), 0}, nil
	}

	t := slices.Index(macroTriggers, trigger)
	if t < 0 {
		return binding{}, Refuse("unknown macro trigger %q", trigger)
	}

	return binding{bindMacro, byte(i), byte(t)}, nil
}

func buildKeys() []Key {
	var keys []Key

	add := func(id, x, y, w, h int, label, def string) {
		keys = append(keys, Key{
			ID:      id,
			Label:   label,
			X:       x,
			Y:       y,
			W:       w,
			H:       h,
			Default: def,
		})
	}

	row := func(first, y int, labels, defs string, xs ...int) {
		l, d := strings.Fields(labels), strings.Fields(defs)
		for i, x := range xs {
			add(first+i, x, y, 25, 27, l[i], d[i])
		}
	}

	add(0, 88, 16, 28, 27, "Esc", "Esc")
	fs := "F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 F11 F12"
	row(1, 16, fs, fs, 126, 156, 186, 217, 255, 287, 317, 347, 386, 416, 447, 478)
	add(56, 515, 16, 25, 27, "Del", "Delete")
	row(21, 53, "` 1 2 3 4 5 6 7 8 9 0 - =", "Backquote 1 2 3 4 5 6 7 8 9 0 Minus Equal",
		90, 120, 150, 180, 210, 240, 271, 302, 332, 362, 393, 423, 453)
	add(34, 489, 53, 50, 27, "Back", "Backspace")
	add(35, 560, 53, 25, 27, "Ins", "Insert")
	add(42, 88, 83, 38, 27, "Tab", "Tab")
	row(43, 83, "Q W E R T Y U I O P [ ]", "Q W E R T Y U I O P LeftBracket RightBracket",
		134, 165, 195, 226, 256, 286, 317, 347, 377, 408, 438, 469)
	add(55, 499, 83, 40, 27, `\`, "Backslash")
	add(36, 560, 83, 25, 27, "Home", "Home")
	add(63, 88, 113, 46, 27, "Caps", "CapsLock")
	row(64, 113, "A S D F G H J K L ; '", "A S D F G H J K L Semicolon Quote",
		142, 173, 203, 234, 263, 293, 324, 355, 385, 415, 446)
	add(75, 478, 113, 61, 27, "Enter", "Enter")
	add(37, 560, 113, 25, 27, "PgUp", "PageUp")
	add(84, 88, 143, 61, 27, "Shift", "LShift")
	row(85, 143, "Z X C V B N M , . /", "Z X C V B N M Comma Period Slash",
		157, 188, 218, 248, 279, 309, 339, 369, 400, 430)
	add(95, 462, 143, 45, 27, "Shift", "RShift")
	add(96, 521, 149, 25, 27, "↑", "Up")
	add(58, 560, 143, 25, 27, "PgDn", "PageDown")
	add(105, 88, 173, 32, 27, "Ctrl", "LCtrl")
	add(106, 126, 173, 32, 27, "Win", "LWin")
	add(107, 164, 173, 32, 27, "Alt", "LAlt")
	add(108, 202, 173, 182, 27, "", "Space")
	add(109, 390, 173, 26, 27, "Alt", "RAlt")
	add(keyFn, 421, 173, 26, 27, "Fn", "Fn")
	add(112, 452, 173, 26, 27, "Ctrl", "RCtrl")
	add(113, 491, 179, 25, 27, "←", "Left")
	add(114, 521, 179, 25, 27, "↓", "Down")
	add(115, 551, 179, 25, 27, "→", "Right")

	return keys
}

// CheckKeymap reports the first key that cannot change, and the first action that is unknown or
// names a missing macro.
func CheckKeymap(actions map[int]string, macros []Macro) error {
	for id, a := range actions {
		if err := checkKey(id); err != nil {
			return err
		}
		if id == keyFn {
			return Refuse("the Fn key cannot be remapped, because its shortcuts are the way back without NCM")
		}
		if _, err := parseAction(a, macros); err != nil {
			return err
		}
	}

	return nil
}

func CheckColors(colors map[int]RGB) error {
	for id := range colors {
		if err := checkKey(id); err != nil {
			return err
		}
	}

	return nil
}

func checkKey(id int) error {
	if !slices.ContainsFunc(Keys, func(k Key) bool { return k.ID == id }) {
		return Refuse("there is no key with ID %d", id)
	}

	return nil
}

func UsesMacro(actions map[int]string) bool {
	for _, a := range actions {
		if strings.HasPrefix(a, macroPrefix) {
			return true
		}
	}

	return false
}
