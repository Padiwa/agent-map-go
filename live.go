package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
	"golang.org/x/term"
)

const pollEvery = 3 * time.Second

// result est l'issue d'une commande lancée derrière la carte.
type result struct {
	text string
	err  error
}

// app relie l'interface aux commandes qu'elle demande.
type app struct {
	ui      *ui
	lend    func(*command) error // laisse le terminal à une commande
	results chan result
	refresh chan struct{}
}

// press applique les touches reçues et indique s'il faut quitter.
func (a *app) press(events []event) bool {
	for _, e := range events {
		if a.ui.handle(e) {
			return true
		}
		c := a.ui.request
		if a.ui.request = nil; c == nil {
			continue
		}
		if !c.screen {
			go func() { a.results <- result{c.done, c.run()} }()
			continue
		}
		if err := a.lend(c); err != nil {
			a.ui.say("", err)
		}
		a.reload()
		return false // les touches suivantes étaient tapées pour l'agent
	}
	return false
}

func (a *app) finish(r result) {
	a.ui.say(r.text, r.err)
	a.reload()
}

// reload demande une nouvelle lecture sans attendre la prochaine échéance.
func (a *app) reload() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// watch charge les sessions régulièrement, et dès qu'on le demande.
func watch(load func() sessions.Snapshot, refresh <-chan struct{}) <-chan sessions.Snapshot {
	snaps := make(chan sessions.Snapshot)
	go func() {
		for {
			snaps <- load()
			select {
			case <-refresh:
			case <-time.After(pollEvery):
			}
		}
	}()
	return snaps
}

func live(src *sessions.Sources, all bool, out int) {
	t := &terminal{in: int(os.Stdin.Fd())}
	t.enter()
	defer t.leave()

	stop, interrupt := make(chan os.Signal, 1), make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP)
	signal.Notify(interrupt, os.Interrupt)

	a := &app{ui: &ui{}, results: make(chan result, 8), refresh: make(chan struct{}, 1)}
	a.lend = func(c *command) error {
		err := t.lend(c)
		select { // un Ctrl+C destiné à l'agent ne ferme pas la carte
		case <-interrupt:
		default:
		}
		return err
	}
	keys, handled := readKeys(os.Stdin)
	snaps := watch(func() sessions.Snapshot { return src.Load(all) }, a.refresh)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		cols, rows, err := term.GetSize(out)
		if err != nil || cols <= 0 || rows <= 0 {
			cols, rows = 100, 30
		}
		fmt.Print("\x1b[H" + strings.Join(a.ui.screen(cols, rows), "\x1b[K\r\n") + "\x1b[K\x1b[J")
		select {
		case <-stop:
			return
		case <-interrupt:
			return
		case <-tick.C: // suit aussi les changements de taille de la fenêtre
			a.ui.frame++
		case s := <-snaps:
			a.ui.update(s)
		case r := <-a.results:
			a.finish(r)
		case events := <-keys:
			if a.press(events) {
				return
			}
			handled <- struct{}{}
		}
	}
}
