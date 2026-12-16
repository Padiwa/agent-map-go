// agent-map : carte mentale des sessions Claude Code, pi et opencode, dans le terminal.
// Lecture seule : n'écrit rien et ne modifie aucune session.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const pollEvery = 3 * time.Second

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const none = " Aucune session ouverte sur cette machine."

func main() {
	once := flag.Bool("once", false, "affiche la carte une fois puis quitte")
	all := flag.Bool("all", false, "inclut les sessions d'arrière-plan terminées")
	var keep time.Duration
	flag.Func("recent", "ajoute les sessions pi et opencode fermées depuis moins de cette `durée` (30m, 12h, 7d…)", func(s string) (err error) {
		keep, err = parseAge(s)
		return err
	})
	showVersion := flag.Bool("version", false, "affiche la version puis quitte")
	flag.Parse()
	if *showVersion {
		fmt.Println("agent-map-go", currentVersion())
		return
	}
	enableANSI()
	src := newSources(keep)
	out := int(os.Stdout.Fd())

	if *once || !term.IsTerminal(out) {
		s := src.load(*all)
		if s.err != nil {
			fmt.Fprintln(os.Stderr, s.err)
			if len(s.list) == 0 {
				os.Exit(1)
			}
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
	live(src, *all, out)
}

// version est remplie à la compilation des releases.
var version string

func currentVersion() string {
	if version != "" {
		return version
	}
	// « go install …@v1.2.3 » enregistre la version dans le binaire.
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// parseAge accepte les durées de Go (30m, 12h) et les jours (7d ou 7j).
func parseAge(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if n := strings.TrimRight(s, "dj"); len(n) == len(s)-1 {
		var days int
		days, err = strconv.Atoi(n)
		if days > 36500 {
			days = 0
		}
		d = time.Duration(days) * 24 * time.Hour
	}
	if err != nil || d <= 0 {
		return 0, errors.New("durée attendue, par exemple 12h ou 7d")
	}
	return d, nil
}

func live(src *sources, all bool, out int) {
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
			snaps <- src.load(all)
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
