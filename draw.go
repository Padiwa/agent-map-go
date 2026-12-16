package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	red, green, yellow, blue, magenta, cyan = "31", "32", "33", "34", "35", "36"
	gray, bold, inverse                     = "90", "1", "7"
)

var palette = []string{cyan, magenta, blue, green, yellow}

// ---------- texte ----------

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.ReplaceAllString(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

func runeWidth(c rune) int {
	in := func(a, b rune) bool { return c >= a && c <= b }
	switch {
	case in(0x300, 0x36f), c == 0x200d, in(0xfe00, 0xfe0f):
		return 0
	case in(0x1100, 0x115f), in(0x2e80, 0xa4cf), in(0xac00, 0xd7a3), in(0xf900, 0xfaff), in(0xff00, 0xff60), in(0x1f300, 0x1faff):
		return 2
	}
	return 1
}

func width(s string) (n int) {
	for _, c := range s {
		n += runeWidth(c)
	}
	return
}

func cut(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if width(s) <= limit {
		return s
	}
	n := 0
	for i, c := range s {
		if n += runeWidth(c); n > limit-1 {
			return s[:i] + "…"
		}
	}
	return s
}

func paint(s string, codes ...string) string {
	if len(codes) == 0 {
		return s
	}
	return "\x1b[" + strings.Join(codes, ";") + "m" + s + "\x1b[0m"
}

// seg est un morceau de ligne : on coupe le texte avant de le colorer.
type seg struct {
	text  string
	codes []string
}

func sg(text string, codes ...string) seg { return seg{text, codes} }

func fit(limit int, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		if limit <= 0 {
			break
		}
		t := cut(s.text, limit)
		limit -= width(t)
		b.WriteString(paint(t, s.codes...))
	}
	return b.String()
}

func ago(t time.Time) string {
	switch d := max(0, time.Since(t)); {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	default:
		return fmt.Sprintf("%d j", int(d.Hours()/24))
	}
}

// ---------- états ----------

const (
	waiting = iota
	failed
	busy
	idle
	closed
)

type look struct {
	kind               int
	icon, color, label string
}

var waitLabels = map[string]string{
	"permission prompt": "attend une autorisation",
	"sandbox request":   "attend un accord sandbox",
	"worker request":    "un sous-agent attend un accord",
	"dialog open":       "une fenêtre de dialogue est ouverte",
}

func lookOf(s Session, spin string) look {
	l := stateOf(s, spin)
	if s.Estimated {
		l.label += " ?"
	}
	return l
}

func stateOf(s Session, spin string) look {
	switch {
	case s.State == "failed":
		return look{failed, "✗", red, "échec"}
	case s.Status == "waiting" || s.State == "blocked":
		label := waitLabels[s.WaitingFor]
		if label == "" {
			label = "attend ta réponse"
		}
		return look{waiting, "●", yellow, label}
	case s.Status == "busy" || s.State == "working":
		return look{busy, spin, cyan, "travaille"}
	case s.Status == "closed":
		return look{closed, "◌", gray, "fermée"}
	case s.Status == "new":
		return look{idle, "○", gray, "ouverte, rien demandé pour l'instant"}
	case s.Status == "unknown":
		return look{idle, "○", gray, "ouverte (installe sqlite3 pour voir les détails)"}
	case s.State == "stopped":
		return look{idle, "■", gray, "arrêtée"}
	}
	return look{idle, "✓", green, "a fini, prête pour la suite"}
}

func header(list []Session) []seg {
	var n [5]int
	for _, s := range list {
		n[lookOf(s, "").kind]++
	}
	color := gray
	if n[waiting] > 0 {
		color = yellow
	}
	h := []seg{sg(fmt.Sprintf(" %d à débloquer ", n[waiting]), color, bold),
		sg(fmt.Sprintf("  %d en cours ", n[busy]), cyan), sg(fmt.Sprintf("  %d au repos ", n[idle]), green)}
	if n[failed] > 0 {
		h = append(h, sg(fmt.Sprintf("  %d en échec ", n[failed]), red))
	}
	if n[closed] > 0 {
		word := "fermées"
		if n[closed] == 1 {
			word = "fermée"
		}
		h = append(h, sg(fmt.Sprintf("  %d %s", n[closed], word), gray))
	}
	return h
}

// Couleurs des agents, dans la palette de 256 : elles évitent celles des états.
var agentColors = map[string]string{"claude": "38;5;173", "pi": "38;5;141", "opencode": "38;5;75"}

// badge est l'étiquette de l'agent : pleine si la session est ouverte.
func badge(s Session) seg {
	agent := s.Agent
	if agent == "" {
		agent = "claude"
	}
	if s.Status == "closed" {
		return sg(" "+agent+" ", agentColors[agent])
	}
	return sg(" "+agent+" ", agentColors[agent], inverse)
}

// nameStyle met en avant les sessions ouvertes et grise les autres.
func nameStyle(l look) string {
	if l.kind == closed {
		return gray
	}
	return bold
}

// ---------- carte ----------

// node est un bloc de lignes ; at est la ligne où arrive la branche.
// owners donne, pour chaque ligne, la session affichée (vide s'il n'y en a pas).
type node struct {
	lines  []string
	owners []string
	at     int
}

// branch relie un nœud à ses enfants.
func branch(label string, labelWidth int, kids []node, color string, gap bool) node {
	var lines, owners []string
	hooks := map[int]bool{}
	first, last := -1, 0
	for i, k := range kids {
		if i > 0 && gap {
			lines, owners = append(lines, ""), append(owners, "")
		}
		last = len(lines) + k.at
		hooks[last] = true
		if first < 0 {
			first = last
		}
		lines, owners = append(lines, k.lines...), append(owners, k.owners...)
	}
	mid := (first + last) / 2
	for y, line := range lines {
		pick := func(onMid, other string) string {
			if y == mid {
				return onMid
			}
			return other
		}
		j := " "
		switch {
		case first == last:
			j = pick("─", " ")
		case y == first:
			j = pick("┬", "╭")
		case y == last:
			j = "╰"
		case y > first && y < last && hooks[y]:
			j = pick("┼", "├")
		case y > first && y < last:
			j = pick("┤", "│")
		}
		if hooks[y] {
			j += "─ "
		} else {
			j += "  "
		}
		lines[y] = pick(label+paint("──", color), strings.Repeat(" ", labelWidth+2)) + paint(j, color) + line
	}
	return node{lines, owners, mid}
}

func leaf(s Session, l look, room int, compact, selected, tag bool) node {
	a := s.Activity
	label := l.label
	if !a.Last.IsZero() && l.kind != busy {
		label += " · " + ago(a.Last)
	}
	head := []seg{sg(l.icon+" ", l.color)}
	used := width(l.icon) + 1
	if tag {
		b := badge(s)
		head, used = append(head, b, sg(" ")), used+width(b.text)+1
	}
	// Un titre trop long est raccourci, pour garder l'état visible.
	title := cut(s.title(), max(12, room-used-width(label)-4))
	name := sg(title, nameStyle(l))
	if selected {
		name = sg(" "+title+" ", bold, inverse)
	}
	lines := []string{fit(room, append(head, name, sg("  "+label, l.color))...)}
	if compact {
		return node{lines, []string{s.key()}, 0}
	}
	var promptStyle []string
	doneColor := green
	if l.kind == closed {
		promptStyle, doneColor = []string{gray}, gray
	}
	if a.Prompt != "" {
		lines = append(lines, fit(room, sg("  « "+cut(a.Prompt, min(70, room-6))+" »", promptStyle...)))
	}
	var detail []seg
	if done, total := a.progress(); total > 0 {
		full := (done*16 + total) / (2 * total) // arrondi sur 8 cases
		detail = append(detail, sg("  "), sg(strings.Repeat("█", full), doneColor),
			sg(strings.Repeat("░", 8-full), gray), sg(fmt.Sprintf(" %d/%d", done, total)))
	}
	if a.Tool != "" && l.kind < idle {
		detail = append(detail, sg("  → "+a.Tool, gray))
	}
	if len(detail) > 0 {
		lines = append(lines, fit(room, detail...))
	}
	owners := make([]string, len(lines))
	for i := range owners {
		owners[i] = s.key()
	}
	return node{lines, owners, 0}
}

// drawing est la carte dessinée ; les sessions commencent après la colonne left.
type drawing struct {
	lines, owners []string
	left          int
}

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

func draw(list []Session, cols int, compact bool, spin, selected string, sort sorting) drawing {
	groups, order := map[string][]Session{}, []string{}
	nameW := 0
	nameOf := func(p string) string { return cut(clean(filepath.Base(p)), 22) }
	for _, s := range list {
		if groups[s.Project] == nil {
			order = append(order, s.Project)
			nameW = max(nameW, width(nameOf(s.Project)))
		}
		groups[s.Project] = append(groups[s.Project], s)
	}
	// Avec plusieurs agents, on précise lequel fait tourner chaque session.
	tag := slices.ContainsFunc(list, func(s Session) bool { return s.Agent != list[0].Agent })
	root := " Agents "
	if len(list) > 0 && !tag {
		root = " " + agentName(list[0].Agent) + " "
	}
	room := max(16, cols-width(root)-nameW-13)
	colors := map[string]string{} // un projet garde sa couleur quand le tri change
	for i, p := range order {
		colors[p] = palette[i%len(palette)]
	}
	switch sort {
	case byName:
		slices.SortStableFunc(order, func(a, b string) int {
			if c := strings.Compare(strings.ToLower(nameOf(a)), strings.ToLower(nameOf(b))); c != 0 {
				return c
			}
			return strings.Compare(a, b)
		})
	case byActivity:
		latest := map[string]time.Time{}
		for _, s := range list {
			if t := s.activity(); t.After(latest[s.Project]) {
				latest[s.Project] = t
			}
		}
		slices.SortStableFunc(order, func(a, b string) int { return latest[b].Compare(latest[a]) })
	}
	var kids []node
	for _, p := range order {
		g, color := groups[p], colors[p]
		slices.SortStableFunc(g, func(x, y Session) int {
			if sort == byActivity {
				return y.activity().Compare(x.activity())
			}
			if d := lookOf(x, "").kind - lookOf(y, "").kind; d != 0 {
				return d
			}
			if x.Status == "closed" { // la plus récente d'abord
				return y.Activity.Last.Compare(x.Activity.Last)
			}
			return int(x.StartedAt/1000 - y.StartedAt/1000)
		})
		var leaves []node
		for _, s := range g {
			leaves = append(leaves, leaf(s, lookOf(s, spin), room, compact, selected != "" && s.key() == selected, tag))
		}
		n := nameOf(p)
		label := paint(" "+n+strings.Repeat(" ", nameW-width(n)+1), bold, inverse, color)
		kids = append(kids, branch(label, nameW+2, leaves, color, !compact))
	}
	n := branch(paint(root, bold, inverse), width(root), kids, gray, true)
	return drawing{n.lines, n.owners, width(root) + nameW + 12}
}
