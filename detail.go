package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
)

// wrap répartit un texte sur plusieurs lignes, en coupant les mots trop longs.
func wrap(s string, limit int) (lines []string) {
	limit = max(2, limit) // un caractère peut occuper deux colonnes
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && width(line)+1+width(word) <= limit {
			line += " " + word
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		for width(word) > limit {
			n, at := 0, 0
			for i, c := range word {
				if n += runeWidth(c); n > limit {
					at = i
					break
				}
			}
			lines, word = append(lines, word[:at]), word[at:]
		}
		line = word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func join(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

func prefixed(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(p, home); err == nil && home != "" && ok && (rest == "" || strings.ContainsAny(rest[:1], `\/`)) {
		p = "~" + rest
	}
	return clean(p)
}

func tokens(n int) string {
	switch {
	case n <= 0:
		return ""
	case n < 1000:
		return fmt.Sprintf("%d tokens", n)
	}
	return fmt.Sprintf("%dk tokens", (n+500)/1000)
}

var kinds = map[string]string{"interactive": "interactive", "background": "arrière-plan"}

// detail dessine la fiche d'une session. Une information absente n'est pas affichée.
func detail(s sessions.Session, cols int, spin string) []string {
	const labelWidth = 11
	a, l := s.Activity, lookOf(s, spin)
	state := l.label
	if !a.Last.IsZero() && l.kind != busy {
		state += " · " + ago(a.Last)
	}
	lines := []string{fit(cols, sg(" "+l.icon+" ", l.color), badge(s), sg(" "+s.Title(), nameStyle(l)), sg("  "+state, l.color)), ""}
	row := func(label, text string) {
		for i, t := range wrap(text, cols-labelWidth-1) {
			if i > 0 {
				label = ""
			}
			lines = append(lines, fit(cols, sg(" "+label+strings.Repeat(" ", labelWidth-width(label)), gray), sg(t)))
		}
	}
	gap := func() {
		if lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
	}

	row("Agent", strings.TrimSpace(sessions.AgentName(s.Agent)+" "+a.Version))
	if a.Title != s.Name {
		row("Titre", a.Title)
	}
	row("Dossier", shortPath(s.Cwd))
	row("Branche", a.Branch)
	row("Modèle", join(strings.TrimPrefix(a.Model, "claude-"), prefixed("effort ", a.Effort), prefixed("mode ", a.Mode)))
	row("Contexte", tokens(a.Context))
	started, pid := "", ""
	if s.StartedAt > 0 {
		started = "démarrée il y a " + ago(time.UnixMilli(s.StartedAt))
	}
	if s.PID > 0 {
		pid = fmt.Sprintf("PID %d", s.PID)
	}
	row("Session", join(kinds[s.Kind], started, pid))
	row("ID", clean(s.Key()))
	gap()
	row("Demande", a.Prompt)
	gap()
	row("Réponse", a.Reply)
	gap()

	if done, total := a.Progress(); total > 0 {
		lines = append(lines, fit(cols, sg(fmt.Sprintf(" Tâches %d/%d", done, total), gray)))
		for _, t := range a.Tasks {
			icon, color := "○", gray
			switch t.Status {
			case "completed":
				icon, color = "✓", green
			case "in_progress":
				icon, color = "▶", cyan
			}
			name := t.Name
			if name == "" {
				name = "tâche " + t.ID
			}
			lines = append(lines, fit(cols, sg("   "+icon+" ", color), sg(name)))
		}
		gap()
	}
	if len(a.Tools) > 0 {
		lines = append(lines, fit(cols, sg(" Derniers outils", gray)))
		for _, t := range a.Tools {
			lines = append(lines, fit(cols, sg("   → ", gray), sg(t)))
		}
	}
	return lines
}
