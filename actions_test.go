package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Padiwa/agent-map-go/sessions"
)

func TestCommands(t *testing.T) {
	bg := sessions.Session{Agent: "claude", Kind: "background", ID: "ab12", SessionID: "s1"}
	tests := []struct {
		name       string
		s          sessions.Session
		open, stop string // vide : refusé
	}{
		{"claude en arrière-plan", bg, "claude attach ab12", "claude stop ab12"},
		{"claude interactive", sessions.Session{Agent: "claude", Kind: "interactive", SessionID: "s1", Status: "idle"}, "", ""},
		{"identifiant en forme d'option", sessions.Session{Agent: "claude", Kind: "background", ID: "--all"}, "", ""},
		{"claude fermée", sessions.Session{Agent: "claude", SessionID: "s1", Status: "closed"}, "claude --resume s1", ""},
		{"pi fermée", sessions.Session{Agent: "pi", SessionID: "p1", Status: "closed"}, "pi --session p1", ""},
		{"pi ouverte", sessions.Session{Agent: "pi", SessionID: "p1", Status: "idle"}, "", ""},
		{"opencode fermée", sessions.Session{Agent: "opencode", SessionID: "ses_1", Status: "closed"}, "opencode --session ses_1", ""},
		{"sans identifiant", sessions.Session{Agent: "pi", Status: "closed"}, "", ""},
	}
	text := func(c command, err error) string {
		if err != nil {
			return ""
		}
		return c.name + " " + strings.Join(c.args, " ")
	}
	for _, tt := range tests {
		if got := text(openCommand(tt.s)); got != tt.open {
			t.Errorf("%s : ouvrir = %q, attendu %q", tt.name, got, tt.open)
		}
		if got := text(stopCommand(tt.s)); got != tt.stop {
			t.Errorf("%s : arrêter = %q, attendu %q", tt.name, got, tt.stop)
		}
	}
}

func typeText(u *ui, s string) {
	for _, c := range s {
		u.handle(event{action: typed, char: c})
	}
}

func actionUI() *ui {
	u := &ui{}
	u.update(sessions.Snapshot{Sessions: []sessions.Session{
		{Agent: "claude", Kind: "background", ID: "ab12", SessionID: "fond", Name: "fond", Status: "busy"},
		{Agent: "pi", SessionID: "ouverte", Name: "ouverte", Cwd: "/b", Status: "new"},
		{Agent: "pi", SessionID: "libre", Name: "libre", Cwd: "/a", Status: "closed"},
		{Agent: "pi", SessionID: "douteuse", Name: "douteuse", Cwd: "/b", Status: "closed"},
	}})
	u.screen(120, 40)
	return u
}

func TestStopNeedsConfirmation(t *testing.T) {
	u := actionUI()
	if typeText(u, "x"); u.ask != nil || u.request != nil {
		t.Fatal("x sans sélection ne doit rien faire")
	}
	u.selected = "fond"
	typeText(u, "x")
	if u.request != nil || !strings.Contains(plain(u.screen(120, 40)), "Arrêter « fond » ?") {
		t.Fatal("x doit demander confirmation")
	}
	if typeText(u, "x"); u.ask != nil || u.request != nil {
		t.Fatal("une autre touche doit annuler")
	}
	typeText(u, "x")
	if u.handle(event{action: enter}); u.request == nil || u.request.args[0] != "stop" || u.request.screen {
		t.Fatalf("Entrée doit arrêter : %+v", u.request)
	}
	u.request = nil
	typeText(u, "x")
	if u.update(sessions.Snapshot{Sessions: u.list[1:]}); u.ask != nil {
		t.Error("la session a disparu : la question aussi")
	}
}

func TestOpenKey(t *testing.T) {
	for key, want := range map[string]string{"fond": "lance", "libre": "lance", "ouverte": "refuse", "douteuse": "demande"} {
		u := actionUI()
		u.selected = key
		typeText(u, "o")
		got := "refuse"
		if u.request != nil && u.request.screen {
			got = "lance"
		} else if u.ask != nil {
			got = "demande"
		}
		if got != want || (got == "refuse") != u.failed {
			t.Errorf("%s : %s, attendu %s (%q)", key, got, want, u.notice)
		}
	}
}

func TestNewAgent(t *testing.T) {
	dir := t.TempDir()
	u := actionUI()
	typeText(u, "n")
	u.handle(event{action: eraseAll})
	typeText(u, filepath.Join(dir, "absent"))
	if u.handle(event{action: enter}); u.form.at != 0 || !strings.Contains(plain(u.screen(120, 40)), "n'existe pas") {
		t.Fatal("un dossier absent doit être refusé")
	}
	u.handle(event{action: eraseAll})
	typeText(u, dir)
	u.handle(event{action: enter})
	if u.handle(event{action: enter}); u.form == nil || u.request != nil {
		t.Fatal("une consigne vide doit être refusée")
	}
	typeText(u, "stop qé")
	u.handle(event{action: erase})
	for _, a := range []action{pasteStart, enter, next, pasteEnd} { // collé sur plusieurs lignes
		u.handle(event{action: a})
	}
	typeText(u, "fin")
	if !strings.Contains(plain(u.screen(120, 40)), "stop q fin▏") {
		t.Errorf("saisie mal affichée :\n%s", plain(u.screen(120, 40)))
	}
	u.handle(event{action: enter})
	if u.form != nil || u.request == nil || u.request.dir != dir || !reflect.DeepEqual(u.request.args, []string{"--bg", " stop q  fin"}) {
		t.Fatalf("lancement = %+v", u.request)
	}

	u = actionUI()
	typeText(u, "nq")
	if u.handle(event{action: back}); u.form != nil || u.request != nil {
		t.Error("Échap doit annuler la saisie")
	}
	u.handle(event{action: pasteStart})
	if u.handle(event{action: typed, char: 'q'}) || u.handle(event{action: typed, char: 'n'}) || u.form != nil {
		t.Error("un texte collé sur la carte ne doit rien déclencher")
	}
}

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripts sh")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := "#!/bin/sh\ncase $1 in\nko) echo 'pas trouvé' >&2; exit 1;;\nfond) sleep 20 & ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "faux-agent"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (command{name: "faux-agent", args: []string{"ko"}}).run(); err == nil || err.Error() != "pas trouvé" {
		t.Errorf("erreur = %v", err)
	}
	if err := (command{name: "faux-agent", args: []string{"fond"}}).run(); err != nil { // garde la sortie ouverte
		t.Errorf("agent resté en fond : %v", err)
	}
	if err := (command{name: "agent-absent"}).run(); err == nil || !strings.Contains(err.Error(), "introuvable") {
		t.Errorf("commande absente : %v", err)
	}
}
