package remap

import (
	"slices"
	"strings"

	"ncm/internal/noir"
)

// Rules are what a person sets up. Keys are IDs from noir.Keys and mean what the key types from
// the factory. Actions are names such as "Esc" or "LCtrl+C".
type Rules struct {
	Holds []Hold `json:"holds"`
	Apps  []App  `json:"apps"`
}

// Hold gives a key a second job while it is held: an action, or a layer when Keys is not empty.
type Hold struct {
	Key  int            `json:"key"`
	Tap  string         `json:"tap"`
	Hold string         `json:"hold,omitempty"`
	Keys map[int]string `json:"keys,omitempty"`
}

// App changes keys and lights while a program is in front. Colors is a color set, from 0.
type App struct {
	App    string         `json:"app"`
	Keys   map[int]string `json:"keys,omitempty"`
	Colors *int           `json:"colors,omitempty"`
}

// ChangesKeys is false when the rules only change lights, which needs no access to typed keys.
func (r Rules) ChangesKeys() bool {
	return len(r.Holds) > 0 || slices.ContainsFunc(r.Apps, func(a App) bool { return len(a.Keys) > 0 })
}

func (r Rules) Check() error {
	_, err := r.compile()

	return err
}

func (r Rules) compile() (plan, error) {
	p := plan{
		duals: map[uint16]dual{},
		apps:  map[string]map[uint16]chord{},
	}

	for _, h := range r.Holds {
		code, err := keyCode(h.Key)
		if err != nil {
			return plan{}, err
		}
		if _, ok := p.duals[code]; ok {
			return plan{}, noir.Refuse("a key has two rules for holding it; keep one")
		}

		d, err := h.compile()
		if err != nil {
			return plan{}, err
		}

		p.duals[code] = d
	}

	for _, a := range r.Apps {
		if a.App == "" || p.apps[a.App] != nil {
			return plan{}, noir.Refuse("each app needs a name and can have one rule")
		}
		if a.Colors != nil && (*a.Colors < 0 || *a.Colors >= noir.ColorSlots) {
			return plan{}, noir.Refuse("color set goes from 1 to %d", noir.ColorSlots)
		}

		keys, err := chords(a.Keys)
		if err != nil {
			return plan{}, err
		}

		p.apps[a.App] = keys
	}

	return p, nil
}

func (h Hold) compile() (dual, error) {
	if (h.Hold == "") == (len(h.Keys) == 0) {
		return dual{}, noir.Refuse("a held key needs either an action or a layer of keys")
	}

	tap, err := parseChord(h.Tap)
	if err != nil {
		return dual{}, err
	}
	if h.Hold != "" {
		hold, err := parseChord(h.Hold)

		return dual{tap: tap, hold: hold}, err
	}

	layer, err := chords(h.Keys)

	return dual{tap: tap, layer: layer}, err
}

func chords(keys map[int]string) (map[uint16]chord, error) {
	out := map[uint16]chord{}
	for id, action := range keys {
		code, err := keyCode(id)
		if err != nil {
			return nil, err
		}

		out[code], err = parseChord(action)
		if err != nil {
			return nil, err
		}
	}

	return out, nil
}

func keyCode(id int) (uint16, error) {
	i := slices.IndexFunc(noir.Keys, func(k noir.Key) bool { return k.ID == id })
	if i < 0 {
		return 0, noir.Refuse("there is no key with ID %d", id)
	}

	code, ok := codes[noir.Keys[i].Default]
	if !ok {
		return 0, noir.Refuse("the %s key works inside the keyboard, so rules cannot use it", noir.Keys[i].Default)
	}

	return code, nil
}

func parseChord(action string) (chord, error) {
	if action == noir.ActionNone {
		return chord{}, nil
	}

	var out chord
	for name := range strings.SplitSeq(action, "+") {
		code, ok := codes[name]
		if !ok {
			return nil, noir.Refuse("rules cannot use the action %q", action)
		}

		out = append(out, code)
	}

	return out, nil
}
