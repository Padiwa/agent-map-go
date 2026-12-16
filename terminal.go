package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"golang.org/x/term"
)

// terminal passe de l'écran de la carte à l'écran normal, et inversement.
type terminal struct {
	in  int
	old *term.State
}

func (t *terminal) enter() {
	if old, err := term.MakeRaw(t.in); err == nil {
		t.old = old
	}
	// Écran secondaire, curseur masqué ; clics, molette et collage signalés au programme.
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?1l\x1b[?1000h\x1b[?1006h\x1b[?2004h")
}

func (t *terminal) leave() {
	fmt.Print("\x1b[?2004l\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")
	if t.old != nil {
		_ = term.Restore(t.in, t.old)
		t.old = nil
	}
}

// lend prête le terminal à une commande, puis reprend l'affichage.
func (t *terminal) lend(c *command) error {
	t.leave()
	defer t.enter()
	err := c.runHere()
	if err != nil { // laisse le temps de lire ce que la commande a écrit
		fmt.Printf("\n%s : %v\nAppuie sur Entrée pour revenir à la carte.", c.name, err)
		b := make([]byte, 1)
		for n, e := os.Stdin.Read(b); e == nil && n > 0 && b[0] != '\n'; n, e = os.Stdin.Read(b) {
		}
	}
	if exit := new(exec.ExitError); errors.As(err, &exit) {
		return fmt.Errorf("%s s'est terminé avec une erreur (%v)", c.name, err)
	}
	return err
}

// readKeys lit le clavier et la souris. La lecture suivante n'a lieu qu'après un
// envoi sur handled : sinon la carte prendrait des touches destinées à l'agent
// ouvert dans le terminal.
func readKeys(in io.Reader) (keys <-chan []event, handled chan<- struct{}) {
	k, h := make(chan []event), make(chan struct{})
	go func() {
		buf := make([]byte, 256)
		var rest []byte
		for {
			n, err := in.Read(buf)
			if err != nil {
				return
			}
			var events []event
			events, rest = parseInput(append(rest, buf[:n]...))
			k <- events
			<-h
		}
	}()
	return k, h
}
