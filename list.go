package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

var groupTitles = [...]string{waiting: "À DÉBLOQUER", failed: "EN ÉCHEC", busy: "EN COURS", idle: "AU REPOS", closed: "FERMÉES"}

func projectName(p string) string { return cut(clean(filepath.Base(p)), 22) }

func compareProjects(a, b string) int {
	if c := strings.Compare(strings.ToLower(projectName(a)), strings.ToLower(projectName(b))); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// projectColors donne à chaque projet une couleur qui ne dépend ni du tri ni de la vue.
func projectColors(list []Session) map[string]string {
	colors := map[string]string{}
	for _, s := range list {
		if colors[s.Project] == "" {
			colors[s.Project] = palette[len(colors)%len(palette)]
		}
	}
	return colors
}

// severalAgents indique s'il faut préciser quel agent fait tourner chaque session.
func severalAgents(list []Session) bool {
	return slices.ContainsFunc(list, func(s Session) bool { return s.Agent != list[0].Agent })
}

func pad(s string, size int) string {
	s = cut(s, size)
	return s + strings.Repeat(" ", max(0, size-width(s)))
}

// drawList dessine une ligne par session : groupées par urgence avec le tri par
// état, sinon à la suite.
func drawList(list []Session, cols int, spin, selected string, sort sorting) drawing {
	colors, tag := projectColors(list), severalAgents(list)
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b Session) int {
		c := 0
		switch sort {
		case byState:
			c = lookOf(a, "").kind - lookOf(b, "").kind
		case byName:
			c = compareProjects(a.Project, b.Project)
		}
		if c != 0 {
			return c
		}
		return b.activity().Compare(a.activity())
	})

	const ageW = 7
	projectW, agentW, titleW := 0, 0, 0
	for _, s := range list {
		projectW = max(projectW, width(projectName(s.Project)))
		titleW = max(titleW, width(s.title()))
		if tag {
			agentW = max(agentW, width(badge(s).text)+2)
		}
	}
	projectW = min(projectW, max(8, cols/5))
	titleW = min(titleW, max(10, (cols-projectW-agentW)/3))
	infoW := max(0, cols-projectW-agentW-titleW-ageW-8)

	var d drawing
	add := func(line, owner string) { d.lines, d.owners = append(d.lines, line), append(d.owners, owner) }
	group := -1
	for _, s := range list {
		l := lookOf(s, spin)
		if sort == byState && l.kind != group {
			if group >= 0 {
				add("", "")
			}
			group = l.kind
			color := l.color
			if group == idle {
				color = green
			}
			add(fit(cols, sg(" "+groupTitles[group], color, bold)), "")
		}
		mark := " "
		if s.Estimated {
			mark = "?"
		}
		segs := []seg{sg(" "+l.icon+mark+" ", l.color), sg(pad(projectName(s.Project), projectW), colors[s.Project]), sg("  ")}
		if tag {
			b := badge(s)
			segs = append(segs, b, sg(strings.Repeat(" ", agentW-width(b.text))))
		}
		title := cut(s.title(), titleW)
		name := sg(title, nameStyle(l))
		if s.key() == selected {
			name = sg(title, bold, inverse)
		}
		segs = append(segs, name, sg(strings.Repeat(" ", titleW-width(title)+2)))
		text, style := rowInfo(s, l)
		age := ""
		if at := s.activity(); !at.IsZero() && l.kind != busy {
			age = ago(at)
		}
		segs = append(segs, sg(pad(text, infoW), style), sg(strings.Repeat(" ", max(0, ageW-width(age)))+age, gray))
		add(fit(cols, segs...), s.key())
	}
	return d
}

// rowInfo choisit l'information la plus utile selon l'état.
func rowInfo(s Session, l look) (text, color string) {
	a := s.Activity
	switch {
	case l.kind == busy:
		if done, total := a.progress(); total > 0 {
			full := (done*8 + total/2) / total
			text = strings.Repeat("█", full) + strings.Repeat("░", 8-full) + fmt.Sprintf(" %d/%d ", done, total)
		}
		if a.Tool != "" {
			text += "→ " + a.Tool
		}
		if text != "" {
			return text, l.color
		}
	case l.kind >= idle && a.Prompt != "":
		return "« " + a.Prompt + " »", gray
	}
	return l.label, l.color
}
