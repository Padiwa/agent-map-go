package main

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Padiwa/agent-map-go/internal/text"
	"github.com/Padiwa/agent-map-go/sessions"
)

func TestParseInput(t *testing.T) {
	tests := []struct {
		in   string
		want []event
		rest string
	}{
		{"q", []event{{action: typed, char: 'q'}}, ""},
		{"\x03", []event{{action: quit}}, ""},
		{"\x1b", []event{{action: back}}, ""},
		{"\x1b[A\x1b[B", []event{{action: up}, {action: down}}, ""},
		{"\x1b[C\x1b[D", []event{{action: open}, {action: left}}, ""},
		{"\t\x1b[Z\r", []event{{action: next}, {action: previous}, {action: enter}}, ""},
		{"\x1b[<0;12;5M\x1b[<0;12;5m", []event{{action: click, x: 12, y: 5}}, ""}, // enfoncé puis relâché
		{"\x1b[<64;1;2M\x1b[<65;1;2M", []event{{action: wheelUp, x: 1, y: 2}, {action: wheelDown, x: 1, y: 2}}, ""},
		{"\x1b[<2;1;1M\x1b[<0;1M\x1b[3~é", []event{{action: typed, char: 'é'}}, ""},
		{"a\xc3", []event{{action: typed, char: 'a'}}, "\xc3"}, // caractère coupé en deux
		{"\x7f\x15", []event{{action: erase}, {action: eraseAll}}, ""},
		{"\x1b[200~\r\x1b[201~", []event{{action: pasteStart}, {action: enter}, {action: pasteEnd}}, ""},
		{"\t\x1b[<0;1", []event{{action: next}}, "\x1b[<0;1"},
	}
	for _, tt := range tests {
		got, rest := parseInput([]byte(tt.in))
		if !reflect.DeepEqual(got, tt.want) || string(rest) != tt.rest {
			t.Errorf("parseInput(%q) = %v, %q ; attendu %v, %q", tt.in, got, rest, tt.want, tt.rest)
		}
	}
}

func testUI() *ui {
	list := sample()
	for i := range list {
		list[i].SessionID = list[i].Name
	}
	u := &ui{}
	u.update(sessions.Snapshot{Sessions: list})
	return u
}

var ansi = text.ANSI

func plain(lines []string) string { return ansi.ReplaceAllString(strings.Join(lines, "\n"), "") }

// Cliquer sur chaque nom visible doit ouvrir la bonne session, même après défilement.
func TestClickOpensSession(t *testing.T) {
	for _, rows := range []int{40, 8} {
		for _, name := range []string{"bloquee", "repos", "occupee-avant", "日本語"} {
			u := testUI()
			found := false
			for range 10 {
				for y, line := range strings.Split(plain(u.screen(120, rows)), "\n") {
					before, _, ok := strings.Cut(line, " "+name+" ")
					if !ok || found || y < top { // « au repos » est aussi dans les compteurs
						continue
					}
					found = true
					u.handle(event{action: click, x: width(before) + 2, y: y + 1})
				}
				if found {
					break
				}
				u.handle(event{action: wheelDown})
			}
			if !found || !u.opened || u.selected != name {
				t.Errorf("%d lignes, clic sur %s : trouvé=%v ouvert=%v choisi=%q", rows, name, found, u.opened, u.selected)
			}
		}
	}
}

func TestClickElsewhere(t *testing.T) {
	u := testUI()
	u.screen(120, 40)
	for _, e := range [][2]int{{60, 1}, {60, 2}, {60, 39}, {60, 40}, {3, 3}} {
		if u.handle(event{action: click, x: e[0], y: e[1]}); u.opened {
			t.Fatalf("le clic %+v ne doit rien ouvrir", e)
		}
	}
}

func TestKeyboard(t *testing.T) {
	u := testUI()
	u.screen(120, 8)
	var seen []string
	for range 6 {
		u.handle(event{action: next})
		seen = append(seen, u.selected)
		if !strings.Contains(plain(u.screen(120, 8)), u.selected) {
			t.Errorf("la sélection %s n'est pas à l'écran", u.selected)
		}
	}
	if want := []string{"bloquee", "occupee-avant", "occupee", "repos", "日本語", "bloquee"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("ordre = %v, attendu %v", seen, want)
	}
	u.handle(event{action: previous})
	u.handle(event{action: open})
	if !u.opened || u.selected != "日本語" {
		t.Fatalf("ouvert=%v choisi=%q", u.opened, u.selected)
	}
	u.handle(event{action: back})
	if u.opened || u.selected != "日本語" {
		t.Error("Échap doit revenir à la carte en gardant la sélection")
	}
	if !u.handle(event{action: typed, char: 'q'}) || !u.handle(event{action: quit}) {
		t.Error("q et Ctrl+C doivent quitter")
	}
}

func TestArrows(t *testing.T) {
	u := testUI()
	press := func(a action) string {
		u.handle(event{action: a})
		return plain(u.screen(120, 8))
	}
	u.screen(120, 8)
	if press(open); u.opened {
		t.Fatal("→ sans sélection ne doit rien ouvrir")
	}
	for _, want := range []string{"bloquee", "occupee-avant", "occupee", "repos"} {
		if text := press(down); u.selected != want || !strings.Contains(text, want) {
			t.Errorf("↓ : choisi %q, attendu %q à l'écran", u.selected, want)
		}
	}
	if press(up); u.selected != "occupee" {
		t.Errorf("↑ : choisi %q", u.selected)
	}
	press(open)
	if !u.opened {
		t.Fatal("→ doit ouvrir la fiche")
	}
	if press(down); u.selected != "occupee" || u.detailScroll != 1 {
		t.Errorf("dans la fiche, ↓ doit défiler : choisi %q, défilement %d", u.selected, u.detailScroll)
	}
	if press(left); u.opened || u.selected != "occupee" {
		t.Error("← doit revenir à la carte en gardant la sélection")
	}
	if press(left); u.selected != "occupee" {
		t.Error("← sur la carte ne doit rien changer")
	}
}

func TestUpdate(t *testing.T) {
	u := testUI()
	u.open("repos")
	u.update(sessions.Snapshot{Sessions: u.list, Err: errors.New("panne")})
	if !u.opened || !strings.Contains(plain(u.screen(120, 40)), "⚠ panne") {
		t.Error("une erreur doit garder la fiche et s'afficher")
	}
	u.update(sessions.Snapshot{Sessions: u.list[1:]})
	if u.opened || u.err != nil {
		t.Error("une session disparue doit refermer la fiche")
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		s     string
		limit int
		want  []string
	}{
		{"", 10, nil},
		{"un deux trois", 7, []string{"un deux", "trois"}},
		{"ab cdefghij", 4, []string{"ab", "cdef", "ghij"}},
		{"日本語", 5, []string{"日本", "語"}},
		{"日本", 0, []string{"日", "本"}},
	}
	for _, tt := range tests {
		if got := wrap(tt.s, tt.limit); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("wrap(%q, %d) = %q, attendu %q", tt.s, tt.limit, got, tt.want)
		}
	}
}

func TestDetail(t *testing.T) {
	s := sessions.Session{Name: "panier", Agent: "claude", SessionID: "s1", Cwd: "/x/boutique", Status: "busy", Kind: "interactive", PID: 42,
		Activity: sessions.Activity{Prompt: "Simplifie " + strings.Repeat("encore ", 40), Reply: "Je regarde", Branch: "main",
			Model: "claude-opus-5-5", Effort: "medium", Context: 84200, Tools: []string{"Edit panier.go"},
			Tasks: []sessions.Task{{Name: "Isoler", Status: "completed"}, {Name: "Tester", Status: "in_progress"}}}}
	text := plain(detail(s, 80, "*"))
	for _, want := range []string{"*  claude  panier  travaille", "opus-5-5 · effort medium", "84k tokens", "interactive · PID 42",
		"Je regarde", "Tâches 1/2", "✓ Isoler", "▶ Tester", "→ Edit panier.go"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q absent de :\n%s", want, text)
		}
	}
	for _, cols := range []int{20, 40, 80} {
		for _, l := range strings.Split(plain(detail(s, cols, "*")), "\n") {
			if width(l) > cols {
				t.Errorf("largeur %d > %d : %q", width(l), cols, l)
			}
		}
	}
	if text := plain(detail(sessions.Session{SessionID: "s2"}, 80, "*")); strings.Contains(text, "Branche") || strings.Contains(text, "Tâches") {
		t.Errorf("les informations absentes ne doivent pas s'afficher :\n%s", text)
	}
}

func TestSort(t *testing.T) {
	ago := func(h int) sessions.Activity {
		return sessions.Activity{Last: time.Now().Add(-time.Duration(h) * time.Hour)}
	}
	u := &ui{}
	u.update(sessions.Snapshot{Sessions: []sessions.Session{
		{SessionID: "z-vieille", Name: "z-vieille", Project: "/p/zoo", Status: "waiting", Activity: ago(5)},
		{SessionID: "z-recente", Name: "z-recente", Project: "/p/zoo", Status: "idle", Activity: ago(2)},
		{SessionID: "b", Name: "b", Project: "/p/Banane", Status: "idle", Activity: ago(9)},
		{SessionID: "a", Name: "a", Project: "/p/abricot", Status: "idle", StartedAt: time.Now().Add(-time.Hour).UnixMilli()},
	}})
	u.selected, u.follow = "b", true
	for _, want := range [][]string{
		{"z-vieille", "z-recente", "b", "a"}, // état
		{"a", "b", "z-vieille", "z-recente"}, // nom, sans tenir compte des majuscules
		{"a", "z-recente", "z-vieille", "b"}, // activité, ou démarrage à défaut
		{"z-vieille", "z-recente", "b", "a"}, // retour au début
	} {
		if text := plain(u.screen(120, 6)); !strings.Contains(text, " b ") {
			t.Errorf("la sélection doit rester à l'écran :\n%s", text)
		}
		var got []string
		for _, o := range u.shown.owners {
			if o != "" && !slices.Contains(got, o) {
				got = append(got, o)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tri par %s = %v, attendu %v", sortLabels[u.order], got, want)
		}
		typeText(u, "s")
	}
	u.opened = true
	before := u.order
	if typeText(u, "s"); u.order != before {
		t.Error("s ne doit rien changer dans une fiche")
	}
}
