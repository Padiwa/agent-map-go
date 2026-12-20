package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
)

func listSample() []sessions.Session {
	last := func(m int) time.Time { return time.Now().Add(-time.Duration(m) * time.Minute) }
	return []sessions.Session{
		{SessionID: "1", Name: "articles", Agent: "opencode", Project: "/p/blog", Status: "idle", Estimated: true, Activity: sessions.Activity{Prompt: "Corrige les fautes", Last: last(5)}},
		{SessionID: "2", Name: "api-auth", Agent: "claude", Project: "/p/boutique", Status: "waiting", WaitingFor: "permission prompt", Activity: sessions.Activity{Prompt: "Ajoute la connexion", Last: last(2)}},
		{SessionID: "3", Name: "refonte-panier", Agent: "pi", Project: "/p/boutique", Status: "busy", Estimated: true, Activity: sessions.Activity{Tool: "edit panier.go", Last: last(0),
			Tasks: []sessions.Task{{Status: "completed"}, {Status: "completed"}, {Status: "completed"}, {}, {}}}},
		{SessionID: "4", Name: "theme", Agent: "opencode", Project: "/p/blog", Status: "closed", Activity: sessions.Activity{Prompt: "Change les couleurs", Last: last(3 * 24 * 60)}},
		{SessionID: "5", Name: "日本語 " + strings.Repeat("long ", 20), Agent: "claude", Project: "/p/Atelier", Status: "idle", Activity: sessions.Activity{Prompt: "Range", Last: last(60)}},
	}
}

func TestDrawList(t *testing.T) {
	for _, tt := range []struct {
		sort sorting
		want string
	}{
		{byState, "-2--3--15--4"}, // un titre par groupe, et une ligne vide entre eux
		{byName, "51423"},
		{byActivity, "32154"},
	} {
		d := drawList(listSample(), 110, "*", "", tt.sort)
		got := ""
		for _, o := range d.owners {
			if o == "" {
				o = "-"
			}
			got += o
		}
		if got != tt.want || len(d.lines) != len(d.owners) {
			t.Errorf("tri par %s : %s, attendu %s", sortLabels[tt.sort], got, tt.want)
		}
	}
	text := plain(drawList(listSample(), 110, "*", "2", byState).lines)
	for _, want := range []string{"À DÉBLOQUER", "attend une autorisation", "*? boutique", "█████░░░ 3/5 → edit panier.go", "« Corrige les fautes »", "3 j"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q absent de :\n%s", want, text)
		}
	}
	for _, cols := range []int{20, 40, 80, 110, 200} {
		for _, l := range strings.Split(plain(drawList(listSample(), cols, "*", "2", byState).lines), "\n") {
			if width(l) > cols {
				t.Errorf("largeur %d > %d : %q", width(l), cols, l)
			}
		}
	}
}

func TestSameOrderInBothViews(t *testing.T) {
	now := time.Now()
	s := func(id, status string, startedAgo, lastAgo time.Duration) sessions.Session {
		return sessions.Session{SessionID: id, Project: "/p", Status: status, StartedAt: now.Add(-startedAgo).UnixMilli(), Activity: sessions.Activity{Last: now.Add(-lastAgo)}}
	}
	list := []sessions.Session{
		s("calme", "idle", time.Hour, 50*time.Minute), s("active", "idle", 5*time.Hour, time.Minute),
		s("travail-2", "busy", time.Hour, 0), s("travail-1", "busy", 2*time.Hour, time.Second),
	}
	for sort, want := range map[sorting]string{byState: "travail-1 travail-2 active calme", byName: "travail-1 travail-2 active calme", byActivity: "travail-2 travail-1 active calme"} {
		for view, d := range map[string]drawing{"arbre": draw(list, 120, true, "*", "", sort), "liste": drawList(list, 120, "*", "", sort)} {
			if got := strings.Join(strings.Fields(strings.Join(d.owners, " ")), " "); got != want {
				t.Errorf("%s par %s : %s, attendu %s", view, sortLabels[sort], got, want)
			}
		}
	}
}

func TestSwitchView(t *testing.T) {
	u := &ui{}
	u.update(sessions.Snapshot{Sessions: listSample()})
	screen := func() string { return plain(u.screen(120, 30)) }
	clickOn := func(word string) {
		before, _, ok := strings.Cut(strings.Split(screen(), "\n")[0], word)
		if !ok {
			t.Fatalf("%q absent de l'en-tête", word)
		}
		u.handle(event{action: click, x: width(before) + 1, y: 1})
	}
	if strings.Contains(screen(), "À DÉBLOQUER") {
		t.Fatal("l'arbre doit être la vue de départ")
	}
	if clickOn("liste"); !strings.Contains(screen(), "À DÉBLOQUER") {
		t.Fatal("un clic sur « liste » doit changer de vue")
	}
	if clickOn("à débloquer"); !u.asList {
		t.Error("un clic sur les compteurs ne doit rien changer")
	}
	for y, line := range strings.Split(screen(), "\n") { // les sessions s'ouvrent aussi depuis la liste
		if strings.Contains(line, "api-auth") {
			u.handle(event{action: click, x: 5, y: y + 1})
		}
	}
	if !u.opened || u.selected != "2" {
		t.Fatalf("clic dans la liste : ouvert=%v choisi=%q", u.opened, u.selected)
	}
	if clickOn("arbre"); u.opened || u.asList || u.selected != "2" {
		t.Error("un clic sur « arbre » doit quitter la fiche et garder la sélection")
	}
	if typeText(u, "v"); !u.asList {
		t.Error("v doit changer de vue")
	}
	if typeText(u, "n"); strings.Contains(screen(), listTab) || u.tabs != 0 {
		t.Error("le choix de la vue doit être caché pendant la saisie")
	}
}
