package main

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type action int

const (
	quit action = iota
	up
	down
	left
	next
	previous
	open
	back
	click
	wheelUp
	wheelDown
	enter
	typed // un caractère
	erase
	eraseAll
	pasteStart
	pasteEnd
)

// event est une touche ou un geste de souris ; x et y partent de 1.
type event struct {
	action
	x, y int
	char rune
}

// parseInput découpe ce que le terminal envoie. Une séquence incomplète est
// rendue dans rest, pour être complétée par la lecture suivante.
func parseInput(in []byte) (events []event, rest []byte) {
	for i := 0; i < len(in); i++ {
		switch in[i] {
		case 0x03:
			events = append(events, event{action: quit})
		case '\t':
			events = append(events, event{action: next})
		case '\r', '\n':
			events = append(events, event{action: enter})
		case 0x7f, 0x08:
			events = append(events, event{action: erase})
		case 0x15: // Ctrl+U
			events = append(events, event{action: eraseAll})
		case 0x1b:
			if i+1 == len(in) || in[i+1] != '[' {
				events = append(events, event{action: back})
				continue
			}
			end := i + 2
			for end < len(in) && (in[end] < '@' || in[end] > '~') {
				end++
			}
			if end == len(in) {
				return events, append([]byte(nil), in[i:]...)
			}
			if e, ok := parseSequence(string(in[i+2:end]), in[end]); ok {
				events = append(events, e)
			}
			i = end
		default:
			if in[i] < ' ' {
				continue
			}
			if !utf8.FullRune(in[i:]) {
				return events, append([]byte(nil), in[i:]...)
			}
			c, n := utf8.DecodeRune(in[i:])
			if i += n - 1; c != utf8.RuneError {
				events = append(events, event{action: typed, char: c})
			}
		}
	}
	return events, nil
}

func parseSequence(params string, final byte) (event, bool) {
	switch {
	case final == 'A':
		return event{action: up}, true
	case final == 'B':
		return event{action: down}, true
	case final == 'C':
		return event{action: open}, true
	case final == 'D':
		return event{action: left}, true
	case final == 'Z':
		return event{action: previous}, true
	case final == '~' && params == "200":
		return event{action: pasteStart}, true
	case final == '~' && params == "201":
		return event{action: pasteEnd}, true
	case final != 'M' || !strings.HasPrefix(params, "<"): // M : bouton enfoncé
		return event{}, false
	}
	p := strings.Split(params[1:], ";")
	if len(p) != 3 {
		return event{}, false
	}
	x, errX := strconv.Atoi(p[1])
	y, errY := strconv.Atoi(p[2])
	a, ok := map[string]action{"0": click, "64": wheelUp, "65": wheelDown}[p[0]]
	return event{action: a, x: x, y: y}, ok && errX == nil && errY == nil
}
