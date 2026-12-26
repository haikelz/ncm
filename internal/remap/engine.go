// Package remap changes keys on the computer, for what the keyboard cannot do itself: layers,
// keys that differ between a tap and a hold, and keys that depend on the app in front.
package remap

import (
	"slices"
	"time"
)

// holdAfter is how long a key with two jobs stays down before it counts as held.
const holdAfter = 200 * time.Millisecond

// Event is a key going down or up. Code is a Linux key code.
type Event struct {
	Code uint16
	Down bool
}

// chord is a key with the modifiers that go down before it. An empty chord does nothing.
type chord []uint16

// dual is a key with one job when tapped and another when held.
type dual struct {
	tap   chord
	hold  chord
	layer map[uint16]chord // active while the key is held
}

type plan struct {
	duals map[uint16]dual
	apps  map[string]map[uint16]chord
}

// Engine turns typed keys into the keys that programs receive. It is not safe for use by more
// than one goroutine.
type Engine struct {
	plan   plan
	app    string
	layers []uint16         // held layer keys, newest last
	down   map[uint16]chord // what each held key sent, so its release matches its press
	count  map[uint16]int   // how many held keys keep a code down

	// While a dual key is undecided, later events wait, because its layer may change them.
	pending  *uint16
	deadline time.Time
	waiting  []Event

	out []Event
}

func newEngine(p plan) *Engine {
	return &Engine{
		plan:  p,
		down:  map[uint16]chord{},
		count: map[uint16]int{},
	}
}

// SetApp changes which app's keys apply. Keys that are down keep their old action.
func (e *Engine) SetApp(app string) {
	e.app = app
}

// Deadline returns when Expire must run, or false when nothing waits.
func (e *Engine) Deadline() (time.Time, bool) {
	return e.deadline, e.pending != nil
}

func (e *Engine) Handle(ev Event, now time.Time) []Event {
	e.Expire(now)
	e.accept(ev, now)

	return e.flush()
}

// Expire turns an undecided key into a held one when its time is up.
func (e *Engine) Expire(now time.Time) []Event {
	if e.pending != nil && !now.Before(e.deadline) {
		e.decide(true, now)
	}

	return e.flush()
}

// ReleaseAll lets go of every key, for when the engine stops.
func (e *Engine) ReleaseAll() []Event {
	out := e.flush()
	for code, n := range e.count {
		if n > 0 {
			out = append(out, Event{Code: code})
		}
	}
	*e = *newEngine(e.plan)

	return out
}

func (e *Engine) flush() []Event {
	out := e.out
	e.out = nil

	return out
}

func (e *Engine) accept(ev Event, now time.Time) {
	if e.pending == nil {
		e.apply(ev, now)
		return
	}

	switch {
	case !ev.Down && ev.Code == *e.pending:
		e.waiting = append(e.waiting, ev)
		e.decide(false, now)
	case !ev.Down && slices.Contains(e.waiting, Event{Code: ev.Code, Down: true}):
		// Another key went down and up inside the hold, so the hold was meant.
		e.waiting = append(e.waiting, ev)
		e.decide(true, now)
	default:
		e.waiting = append(e.waiting, ev)
	}
}

func (e *Engine) decide(held bool, now time.Time) {
	code := *e.pending
	d := e.plan.duals[code]
	waiting := e.waiting
	e.pending, e.waiting = nil, nil

	switch {
	case !held:
		e.press(code, d.tap)
	case d.layer != nil:
		e.layers = append(e.layers, code)
		e.press(code, nil)
	default:
		e.press(code, d.hold)
	}

	for _, ev := range waiting {
		e.accept(ev, now)
	}
}

func (e *Engine) apply(ev Event, now time.Time) {
	if !ev.Down {
		e.release(ev.Code)
		return
	}
	if _, held := e.down[ev.Code]; held {
		return
	}

	if action, ok := e.inLayer(ev.Code); ok {
		e.press(ev.Code, action)
		return
	}
	if _, ok := e.plan.duals[ev.Code]; ok {
		code := ev.Code
		e.pending = &code
		e.deadline = now.Add(holdAfter)

		return
	}
	if action, ok := e.plan.apps[e.app][ev.Code]; ok {
		e.press(ev.Code, action)
		return
	}

	e.press(ev.Code, chord{ev.Code})
}

func (e *Engine) inLayer(code uint16) (chord, bool) {
	for _, layer := range slices.Backward(e.layers) {
		if action, ok := e.plan.duals[layer].layer[code]; ok {
			return action, true
		}
	}

	return nil, false
}

func (e *Engine) press(code uint16, action chord) {
	e.down[code] = action
	for _, c := range action {
		e.count[c]++
		if e.count[c] == 1 {
			e.out = append(e.out, Event{Code: c, Down: true})
		}
	}
}

func (e *Engine) release(code uint16) {
	action, ok := e.down[code]
	if !ok {
		return
	}

	delete(e.down, code)
	e.layers = slices.DeleteFunc(e.layers, func(l uint16) bool { return l == code })
	for _, c := range slices.Backward(action) {
		e.count[c]--
		if e.count[c] == 0 {
			e.out = append(e.out, Event{Code: c})
		}
	}
}
