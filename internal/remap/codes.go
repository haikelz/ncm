package remap

// codes maps NCM's action names to Linux key codes, from linux/input-event-codes.h.
var codes = map[string]uint16{
	"A": 30, "B": 48, "C": 46, "D": 32, "E": 18, "F": 33, "G": 34, "H": 35, "I": 23, "J": 36,
	"K": 37, "L": 38, "M": 50, "N": 49, "O": 24, "P": 25, "Q": 16, "R": 19, "S": 31, "T": 20,
	"U": 22, "V": 47, "W": 17, "X": 45, "Y": 21, "Z": 44,

	"1": 2, "2": 3, "3": 4, "4": 5, "5": 6, "6": 7, "7": 8, "8": 9, "9": 10, "0": 11,

	"Enter": 28, "Esc": 1, "Backspace": 14, "Tab": 15, "Space": 57, "CapsLock": 58, "Menu": 127,
	"Minus": 12, "Equal": 13, "LeftBracket": 26, "RightBracket": 27, "Backslash": 43,
	"Semicolon": 39, "Quote": 40, "Backquote": 41, "Comma": 51, "Period": 52, "Slash": 53,

	"F1": 59, "F2": 60, "F3": 61, "F4": 62, "F5": 63, "F6": 64,
	"F7": 65, "F8": 66, "F9": 67, "F10": 68, "F11": 87, "F12": 88,

	"PrintScreen": 99, "ScrollLock": 70, "Pause": 119, "Insert": 110, "Home": 102, "PageUp": 104,
	"Delete": 111, "End": 107, "PageDown": 109, "Right": 106, "Left": 105, "Down": 108, "Up": 103,

	"NumLock": 69, "NumDivide": 98, "NumMultiply": 55, "NumSubtract": 74, "NumAdd": 78, "NumEnter": 96,
	"Num1": 79, "Num2": 80, "Num3": 81, "Num4": 75, "Num5": 76, "Num6": 77, "Num7": 71, "Num8": 72,
	"Num9": 73, "Num0": 82, "NumDecimal": 83,

	"LCtrl": 29, "LShift": 42, "LAlt": 56, "LWin": 125, "RCtrl": 97, "RShift": 54, "RAlt": 100, "RWin": 126,

	"PlayPause": 164, "Stop": 166, "Previous": 165, "Next": 163,
	"VolumeDown": 114, "VolumeUp": 115, "Mute": 113, "MediaPlayer": 226,
	"Computer": 157, "Calculator": 140, "Mail": 155,
	"BrowserHome": 172, "BrowserSearch": 217, "BrowserBack": 158, "BrowserForward": 159,
	"BrowserRefresh": 173, "BrowserStop": 128, "BrowserFavorites": 156,

	"Power": 116, "Sleep": 142, "Wake": 143,
}
