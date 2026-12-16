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
			lines = draw(s.list, cols, false, "▶")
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
	fmt.Print("\x1b[?1049h\x1b[?25l")
	defer fmt.Print("\x1b[?25h\x1b[?1049l")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	keys := make(chan string)
	go func() {
		buf := make([]byte, 64)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			keys <- string(buf[:n])
		}
	}()
	snaps := make(chan snapshot)
	go func() {
		for {
			snaps <- load(reader, all)
			time.Sleep(pollEvery)
		}
	}()

	var list []Session
	var lastErr error
	loaded, frame, scroll := false, 0, 0
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		scroll = render(out, list, lastErr, loaded, frame, scroll)
		select {
		case <-stop:
			return
		case <-tick.C: // suit aussi les changements de taille de la fenêtre
			frame++
		case s := <-snaps:
			if lastErr = s.err; s.err == nil { // en cas d'erreur, on garde la dernière carte
				list, loaded = s.list, true
			}
		case k := <-keys:
			switch k {
			case "q", "\x03":
				return
			case "\x1b[A":
				scroll--
			case "\x1b[B":
				scroll++
			}
		}
	}
}

func render(out int, list []Session, err error, loaded bool, frame, scroll int) int {
	cols, rows, e := term.GetSize(out)
	if e != nil || cols <= 0 || rows <= 0 {
		cols, rows = 100, 30
	}
	space := max(1, rows-4)
	var lines []string
	switch {
	case !loaded && err == nil:
		lines = []string{" Recherche des sessions…"}
	case loaded && len(list) == 0:
		lines = []string{none}
	case loaded:
		spin := spinner[frame%len(spinner)]
		if lines = draw(list, cols, false, spin); len(lines) > space {
			lines = draw(list, cols, true, spin)
		}
	}
	scroll = max(0, min(scroll, len(lines)-space))
	help := " q quitter"
	if len(lines) > space {
		help += " · ↑↓ défiler"
	}
	foot := sg(help, gray)
	if err != nil {
		foot = sg(" ⚠ "+err.Error(), red)
	}
	screen := append([]string{fit(cols-1, header(list)...), ""}, lines[scroll:min(len(lines), scroll+space)]...)
	for len(screen) < rows-1 {
		screen = append(screen, "")
	}
	screen = append(screen, fit(cols-1, foot))
	fmt.Print("\x1b[H" + strings.Join(screen, "\x1b[K\r\n") + "\x1b[K\x1b[J")
	return scroll
}
