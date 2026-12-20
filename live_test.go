package main

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
)

func testApp(lend func(*command) error) *app {
	return &app{ui: actionUI(), lend: lend, results: make(chan result, 1), refresh: make(chan struct{}, 1)}
}

func TestPressLendsTerminal(t *testing.T) {
	var lent []string
	a := testApp(func(c *command) error { lent = append(lent, c.name); return errors.New("panne") })
	a.ui.selected = "libre"
	// Le q suivant était tapé pour l'agent : il ne doit pas fermer la carte.
	if a.press([]event{{action: typed, char: 'o'}, {action: typed, char: 'q'}}) {
		t.Fatal("la carte ne doit pas se fermer")
	}
	if len(lent) != 1 || lent[0] != "pi" || a.ui.notice != "panne" || len(a.refresh) != 1 {
		t.Errorf("prêté à %v, message %q, %d rechargement", lent, a.ui.notice, len(a.refresh))
	}
	if a.press(nil); len(lent) != 1 {
		t.Error("une commande ne doit être lancée qu'une fois")
	}
	if !a.press([]event{{action: typed, char: 'q'}}) {
		t.Error("q doit quitter")
	}
}

func TestPressRunsBehind(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // claude est introuvable
	a := testApp(func(*command) error { t.Error("le terminal ne doit pas être prêté"); return nil })
	a.ui.selected = "fond"
	a.press([]event{{action: typed, char: 'x'}, {action: enter}})
	select {
	case r := <-a.results:
		a.finish(r)
	case <-time.After(5 * time.Second):
		t.Fatal("pas de résultat")
	}
	if !a.ui.failed || !strings.Contains(a.ui.notice, "introuvable") || len(a.refresh) != 1 {
		t.Errorf("message %q, %d rechargement", a.ui.notice, len(a.refresh))
	}
}

// Tant que les touches reçues ne sont pas traitées, le clavier n'est pas relu.
func TestReadKeysWaits(t *testing.T) {
	in, out := io.Pipe()
	keys, handled := readKeys(in)
	go func() { _, _ = out.Write([]byte("o")) }()
	<-keys
	written := make(chan struct{})
	go func() { _, _ = out.Write([]byte("\xc3")); _, _ = out.Write([]byte("\xa9")); close(written) }()
	select {
	case <-written:
		t.Fatal("lecture avant la fin du traitement")
	case <-time.After(50 * time.Millisecond):
	}
	handled <- struct{}{}
	if events := <-keys; len(events) != 0 {
		t.Errorf("caractère incomplet : %v", events)
	}
	handled <- struct{}{}
	if events := <-keys; len(events) != 1 || events[0].char != 'é' {
		t.Errorf("caractère recollé : %v", events)
	}
}

func TestWatchRefresh(t *testing.T) {
	refresh := make(chan struct{}, 1)
	snaps := watch(func() sessions.Snapshot { return sessions.Snapshot{} }, refresh)
	<-snaps
	refresh <- struct{}{}
	select {
	case <-snaps:
	case <-time.After(pollEvery / 2):
		t.Error("un rechargement demandé ne doit pas attendre")
	}
}
