package remap

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

const (
	keyA     = 30
	keyB     = 48
	keyH     = 35
	keyCaps  = 58
	keyCtrl  = 29
	keyEsc   = 1
	keyLeft  = 105
	keySpace = 57
)

var names = map[uint16]string{
	keyA: "a", keyB: "b", keyH: "h", keyCaps: "caps", keyCtrl: "ctrl", keyEsc: "esc", keyLeft: "left", keySpace: "space",
}

func testPlan() plan {
	return plan{
		duals: map[uint16]dual{
			keyCaps:  {tap: chord{keyEsc}, hold: chord{keyCtrl}},
			keySpace: {tap: chord{keySpace}, layer: map[uint16]chord{keyH: {keyLeft}, keyB: {keyCtrl, keyLeft}}},
		},
		apps: map[string]map[uint16]chord{
			"game": {keyA: {keyB}, keyB: {}},
		},
	}
}

// play types steps such as "+a@10", which presses a after 10 ms, and returns what programs get.
func play(e *Engine, steps string) string {
	codes := map[string]uint16{}
	for code, name := range names {
		codes[name] = code
	}

	var got []string
	record := func(events []Event) {
		for _, ev := range events {
			sign := "-"
			if ev.Down {
				sign = "+"
			}
			got = append(got, sign+names[ev.Code])
		}
	}

	for step := range strings.FieldsSeq(steps) {
		var ms int
		key, at, _ := strings.Cut(step[1:], "@")
		if _, err := fmt.Sscan(at, &ms); err != nil {
			panic(err)
		}

		now := time.UnixMilli(int64(ms))
		if due, ok := e.Deadline(); ok && !now.Before(due) {
			record(e.Expire(due))
		}
		if key != "" {
			record(e.Handle(Event{Code: codes[key], Down: step[0] == '+'}, now))
		}
	}

	return strings.Join(got, " ")
}

func TestEngine(t *testing.T) {
	for _, c := range []struct {
		name  string
		app   string
		steps string
		want  string
	}{
		{name: "plain key", steps: "+a@0 -a@50", want: "+a -a"},
		{name: "tap", steps: "+caps@0 -caps@199", want: "+esc -esc"},
		{name: "hold by time", steps: "+caps@0 .@200 -caps@300", want: "+ctrl -ctrl"},
		{name: "hold by using another key", steps: "+caps@0 +a@50 -a@80 -caps@100", want: "+ctrl +a -a -ctrl"},
		{name: "fast typing over a tap", steps: "+space@0 +a@60 -space@90 -a@120", want: "+space +a -space -a"},
		{name: "key held from before a tap", steps: "+a@0 +space@50 -a@70 -space@90", want: "+a +space -a -space"},
		{name: "layer", steps: "+space@0 +h@250 -h@280 -space@300", want: "+left -left"},
		{name: "layer inside the hold time", steps: "+space@0 +h@50 -h@80 -space@100", want: "+left -left"},
		{name: "layer adds a modifier", steps: "+space@0 +b@250 -b@280 -space@300", want: "+ctrl +left -left -ctrl"},
		{name: "layer key outlives its layer", steps: "+space@0 +h@250 -space@260 -h@280", want: "+left -left"},
		{name: "key without a job in the layer", steps: "+space@0 +a@250 -a@260 -space@300", want: "+a -a"},
		{name: "two keys keep one code down", steps: "+ctrl@0 +caps@10 .@210 -ctrl@220 -caps@230", want: "+ctrl -ctrl"},
		{name: "app key", app: "game", steps: "+a@0 -a@10", want: "+b -b"},
		{name: "app turns a key off", app: "game", steps: "+b@0 -b@10", want: ""},
		{name: "another app", app: "editor", steps: "+a@0 -a@10", want: "+a -a"},
		{name: "release without a press", steps: "-a@0 +b@10 -b@20", want: "+b -b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEngine(testPlan())
			e.SetApp(c.app)

			if got := play(e, c.steps); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestAppChangeKeepsHeldKeys(t *testing.T) {
	e := newEngine(testPlan())
	e.SetApp("game")
	got := play(e, "+a@0")
	e.SetApp("editor")

	if got += " " + play(e, "-a@10"); got != "+b -b" {
		t.Errorf("got %s", got)
	}
}

// Whatever a person types, programs must see each code go down and up in turn, and nothing may
// stay down once every key is up.
func TestNoKeyStaysDown(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	keys := []uint16{keyA, keyB, keyH, keyCaps, keyCtrl, keySpace}

	for round := range 3000 {
		e := newEngine(testPlan())
		held := map[uint16]bool{}
		sent := map[uint16]bool{}
		now := time.UnixMilli(0)
		check := func(events []Event) {
			for _, ev := range events {
				if sent[ev.Code] == ev.Down {
					t.Fatalf("round %d: %s sent twice in a row with down %t", round, names[ev.Code], ev.Down)
				}
				sent[ev.Code] = ev.Down
			}
		}
		step := func(code uint16) {
			now = now.Add(time.Duration(random.IntN(150)) * time.Millisecond)
			if due, ok := e.Deadline(); ok && !now.Before(due) {
				check(e.Expire(due))
			}
			held[code] = !held[code]
			check(e.Handle(Event{Code: code, Down: held[code]}, now))
		}

		for range 40 {
			step(keys[random.IntN(len(keys))])
			e.SetApp([]string{"game", "editor"}[random.IntN(2)])
		}
		for _, code := range keys {
			if held[code] {
				step(code)
			}
		}
		check(e.Expire(now.Add(time.Second)))

		for code, down := range sent {
			if down {
				t.Fatalf("round %d: %s stayed down", round, names[code])
			}
		}
	}
}
