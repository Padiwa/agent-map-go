package main

import (
	"cmp"
	"strings"
	"time"
)

// sorting est l'ordre de la carte.
type sorting int

const (
	byState    sorting = iota // ce qui attend d'abord
	byName                    // projets par ordre alphabétique
	byActivity                // le plus récent d'abord
)

var sortLabels = []string{"état", "nom de projet", "dernière activité"}

// activity est la date du dernier échange, sinon celle du démarrage.
func (s Session) activity() time.Time {
	if s.Activity.Last.IsZero() && s.StartedAt > 0 {
		return time.UnixMilli(s.StartedAt)
	}
	return s.Activity.Last
}

// compare range deux sessions d'un même projet ou d'une même liste.
func (o sorting) compare(a, b Session) int {
	if o != byActivity {
		kind := lookOf(a, "").kind
		if c := cmp.Compare(kind, lookOf(b, "").kind); c != 0 {
			return c
		}
		if kind == busy { // ordre fixe : leur dernière activité change sans cesse
			return cmp.Compare(a.StartedAt, b.StartedAt)
		}
	}
	return b.activity().Compare(a.activity())
}

func compareProjects(a, b string) int {
	if c := strings.Compare(strings.ToLower(projectName(a)), strings.ToLower(projectName(b))); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
