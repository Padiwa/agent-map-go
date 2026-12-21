// Package text nettoie et mesure les textes venus des agents, pour la lecture
// des sessions comme pour leur affichage.
package text

import (
	"regexp"
	"strings"
	"unicode"
)

// ANSI reconnaît les séquences d'échappement du terminal.
var ANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// Clean retire les séquences d'échappement et les caractères de contrôle, et
// réduit les suites d'espaces.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ANSI.ReplaceAllString(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

// RuneWidth donne le nombre de colonnes qu'occupe un caractère.
func RuneWidth(c rune) int {
	in := func(a, b rune) bool { return c >= a && c <= b }
	switch {
	case in(0x300, 0x36f), c == 0x200d, in(0xfe00, 0xfe0f):
		return 0
	case in(0x1100, 0x115f), in(0x2e80, 0xa4cf), in(0xac00, 0xd7a3), in(0xf900, 0xfaff), in(0xff00, 0xff60), in(0x1f300, 0x1faff):
		return 2
	}
	return 1
}

// Width donne le nombre de colonnes qu'occupe un texte.
func Width(s string) (n int) {
	for _, c := range s {
		n += RuneWidth(c)
	}
	return
}

// Cut raccourcit un texte à limit colonnes, en finissant par « … » s'il est coupé.
func Cut(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if Width(s) <= limit {
		return s
	}
	n := 0
	for i, c := range s {
		if n += RuneWidth(c); n > limit-1 {
			return s[:i] + "…"
		}
	}
	return s
}
