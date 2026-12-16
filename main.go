// claude-map : carte mentale des sessions Claude Code, dans le terminal.
// Lecture seule : n'écrit rien et ne modifie aucune session.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const pollEvery = 3 * time.Second

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type snapshot struct {
	list []Session
	err  error
}

func load(r *Reader, all bool) snapshot {
	list, err := listSessions(all)
	for i := range list {
		list[i].Project = projectOf(list[i].Cwd)
		list[i].Activity = r.Read(list[i].SessionID)
	}
	return snapshot{list, err}
}

const none = " Aucune session Claude Code ouverte sur cette machine."

func main() {
	once := flag.Bool("once", false, "affiche la carte une fois puis quitte")
	all := flag.Bool("all", false, "inclut les sessions d'arrière-plan terminées")
	flag.Parse()
	enableANSI()
	reader := &Reader{logs: map[string]*history{}}
	out := int(os.Stdout.Fd())

	if *once || !term.IsTerminal(out) {
		s := load(reader, *all)
		if s.err != nil {
			fmt.Fprintln(os.Stderr, s.err)
			os.Exit(1)
		}
		cols, _, err := term.GetSize(out)
		if err != nil {
			cols = 100
		}
		lines := []string{none}
		if len(s.list) > 0 {
			lines = draw(s.list, cols, false, "▶", "").lines
		}
		fmt.Println(fit(cols, header(s.list)...) + "\n\n" + strings.Join(lines, "\n"))
		return
	}
	live(reader, *all, out)
}

func live(reader *Reader, all bool, out int) {
	in := int(os.Stdin.Fd())
	if old, err := term.MakeRaw(in); err == nil {
		defer term.Restore(in, old)
	}
	// Écran secondaire, curseur masqué, clics et molette transmis au programme.
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h")
	defer fmt.Print("\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	keys := make(chan []event)
	go func() {
		buf := make([]byte, 256)
		var rest []byte
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			var events []event
			events, rest = parseInput(append(rest, buf[:n]...))
			keys <- events
		}
	}()
	snaps := make(chan snapshot)
	go func() {
		for {
			snaps <- load(reader, all)
			time.Sleep(pollEvery)
		}
	}()

	u := &ui{}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		cols, rows, err := term.GetSize(out)
		if err != nil || cols <= 0 || rows <= 0 {
			cols, rows = 100, 30
		}
		fmt.Print("\x1b[H" + strings.Join(u.screen(cols, rows), "\x1b[K\r\n") + "\x1b[K\x1b[J")
		select {
		case <-stop:
			return
		case <-tick.C: // suit aussi les changements de taille de la fenêtre
			u.frame++
		case s := <-snaps:
			u.update(s)
		case events := <-keys:
			for _, e := range events {
				if u.handle(e) {
					return
				}
			}
		}
	}
}
