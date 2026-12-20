package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
)

func TestFit(t *testing.T) {
	got := fit(6, sg("abc", red), sg("defgh"), sg("perdu"))
	if want := "\x1b[31mabc\x1b[0mde…"; got != want {
		t.Errorf("fit = %q, attendu %q", got, want)
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Hour:       "0 s", // horloge décalée
		5 * time.Minute:  "5 min",
		3 * time.Hour:    "3 h",
		50 * time.Hour:   "2 j",
		90 * time.Second: "1 min",
	} {
		if got := ago(time.Now().Add(-d)); got != want {
			t.Errorf("ago(%v) = %q, attendu %q", d, got, want)
		}
	}
}

func TestLookOf(t *testing.T) {
	tests := []struct {
		s     sessions.Session
		kind  int
		label string
	}{
		{sessions.Session{State: "failed", Status: "busy"}, failed, "échec"},
		{sessions.Session{Status: "waiting", WaitingFor: "permission prompt"}, waiting, "attend une autorisation"},
		{sessions.Session{Status: "waiting", WaitingFor: "inconnu"}, waiting, "attend ta réponse"},
		{sessions.Session{State: "blocked"}, waiting, "attend ta réponse"},
		{sessions.Session{Status: "busy"}, busy, "travaille"},
		{sessions.Session{State: "working"}, busy, "travaille"},
		{sessions.Session{State: "stopped"}, idle, "arrêtée"},
		{sessions.Session{Status: "closed"}, closed, "fermée"},
		{sessions.Session{Status: "idle"}, idle, "a fini, prête pour la suite"},
	}
	for _, tt := range tests {
		if l := lookOf(tt.s, "*"); l.kind != tt.kind || l.label != tt.label {
			t.Errorf("lookOf(%+v) = %+v", tt.s, l)
		}
	}
}

func TestHeader(t *testing.T) {
	list := []sessions.Session{{Status: "waiting"}, {Status: "busy"}, {Status: "busy"}, {Status: "idle"}}
	got := clean(fit(200, header(list)...))
	if want := "1 à débloquer 2 en cours 1 au repos"; got != want {
		t.Errorf("header = %q, attendu %q", got, want)
	}
	got = clean(fit(200, header(append(list, sessions.Session{State: "failed"}))...))
	if !strings.HasSuffix(got, "1 en échec") {
		t.Errorf("header = %q, échec absent", got)
	}
}

func sample() []sessions.Session {
	return []sessions.Session{
		{Name: "repos", Project: "/x/boutique", Status: "idle", StartedAt: 1000},
		{Name: "occupee", Project: "/x/boutique", Status: "busy", StartedAt: 3000,
			Activity: sessions.Activity{Prompt: strings.Repeat("très long ", 20), Tool: "Edit panier.go", Tasks: []sessions.Task{{Status: "completed"}, {Status: "pending"}}}},
		{Name: "bloquee", Project: "/x/boutique", Status: "waiting", StartedAt: 4000},
		{Name: "occupee-avant", Project: "/x/boutique", Status: "busy", StartedAt: 2000},
		{Name: "日本語", Project: "/y/blog", Status: "idle"},
	}
}

// TestDrawSources dessine les sessions que TestSources lit dans le paquet sessions.
func TestDrawSources(t *testing.T) {
	text := plain(draw([]sessions.Session{
		{SessionID: "c1", Name: "un", Agent: "claude", Cwd: "/a", Project: "/a", Status: "idle"},
		{SessionID: "p1", Name: "session p1", Agent: "pi", Cwd: "/a", Project: "/a", Status: "busy", Estimated: true},
	}, 120, false, "*", "", byState).lines)
	for _, want := range []string{" Agents ", " claude  un  a fini", " pi  session p1  travaille ?"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q absent de :\n%s", want, text)
		}
	}
}

func TestDrawOrder(t *testing.T) {
	text := ansi.ReplaceAllString(strings.Join(draw(sample(), 120, false, "*", "", byState).lines, "\n"), "")
	pos := -1
	for _, want := range []string{"● bloquee", "* occupee-avant", "* occupee ", "████░░░░ 1/2  → Edit panier.go", "✓ repos", "✓ 日本語"} {
		i := strings.Index(text, want)
		if i <= pos {
			t.Errorf("%q absent ou mal placé dans :\n%s", want, text)
		}
		pos = i
	}
	for _, p := range []string{"boutique", "blog"} {
		if strings.Count(text, p) != 1 {
			t.Errorf("le projet %s doit apparaître une fois :\n%s", p, text)
		}
	}
}

func TestAgentAndClosedStyles(t *testing.T) {
	list := []sessions.Session{
		{Name: "a", Agent: "claude", Status: "idle", Activity: sessions.Activity{Prompt: "un"}},
		{Name: "b", Agent: "pi", Status: "idle"},
		{Name: "c", Agent: "opencode", Status: "closed", Activity: sessions.Activity{Prompt: "deux", Tasks: []sessions.Task{{Status: "completed"}}}},
	}
	lines := draw(list, 120, false, "*", "", byState).lines
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		paint(" claude ", agentColors["claude"], inverse) + " " + paint("a", bold),
		paint(" pi ", agentColors["pi"], inverse) + " " + paint("b", bold),
		paint(" opencode ", agentColors["opencode"]) + " " + paint("c", gray),
		"  « un »", paint("  « deux »", gray), paint("████████", gray),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q absent de :\n%s", want, text)
		}
	}
	if text := plain(draw(list[:1], 120, false, "*", "", byState).lines); strings.Contains(text, " claude ") {
		t.Errorf("pas d'étiquette avec un seul agent :\n%s", text)
	}
}

func TestLongTitleKeepsState(t *testing.T) {
	list := []sessions.Session{{Name: strings.Repeat("titre ", 30), SessionID: "s1", Status: "waiting"}}
	for _, selected := range []string{"", "s1"} {
		if text := plain(draw(list, 100, false, "*", selected, byState).lines); !strings.Contains(text, "…") || !strings.Contains(text, "attend ta réponse") {
			t.Errorf("l'état doit rester visible :\n%s", text)
		}
	}
}

func TestDrawCompact(t *testing.T) {
	text := strings.Join(draw(sample(), 120, true, "*", "", byState).lines, "\n")
	if strings.Contains(text, "«") || strings.Contains(text, "Edit") {
		t.Errorf("le mode compact ne doit pas afficher les détails :\n%s", text)
	}
}

// Aucune ligne ne doit dépasser la fenêtre, sinon le terminal la replie.
func TestDrawFitsWindow(t *testing.T) {
	for _, cols := range []int{60, 80, 120, 200} {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/%v", cols, compact), func(t *testing.T) {
				for _, l := range draw(sample(), cols, compact, "*", "", byState).lines {
					if w := width(ansi.ReplaceAllString(l, "")); w > cols {
						t.Errorf("largeur %d > %d : %q", w, cols, l)
					}
				}
			})
		}
	}
}
