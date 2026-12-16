// agent-map : carte mentale des sessions Claude Code, pi et opencode, dans le terminal.
// La carte ne modifie aucune session : seules les touches o, n et x agissent sur les agents.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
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
	once := flag.Bool("once", false, "print the map once and exit")
	all := flag.Bool("all", false, "include Claude Code's completed background sessions")
	var keep time.Duration
	flag.Func("recent", "add pi and opencode sessions closed less than this `duration` ago (30m, 12h, 7d...)", func(s string) (err error) {
		keep, err = parseAge(s)
		return err
	})
	showVersion := flag.Bool("version", false, "print the version and exit")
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
		return 0, errors.New("expected a duration such as 12h or 7d")
	}
	return d, nil
}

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

func live(src *sources, all bool, out int) {
	t := &terminal{in: int(os.Stdin.Fd())}
	t.enter()
	defer t.leave()

	stop, interrupt := make(chan os.Signal, 1), make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP)
	signal.Notify(interrupt, os.Interrupt)
	// Le clavier n'est relu qu'après le traitement des touches reçues : sinon la
	// carte prendrait des touches destinées à l'agent ouvert dans le terminal.
	keys, handled := make(chan []event), make(chan struct{})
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
			<-handled
		}
	}()
	snaps, refresh := make(chan snapshot), make(chan struct{}, 1)
	go func() {
		for {
			snaps <- src.load(all)
			select {
			case <-refresh:
			case <-time.After(pollEvery):
			}
		}
	}()
	reload := func() {
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	type result struct {
		text string
		err  error
	}
	results := make(chan result, 8)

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
		case <-interrupt:
			return
		case <-tick.C: // suit aussi les changements de taille de la fenêtre
			u.frame++
		case s := <-snaps:
			u.update(s)
		case r := <-results:
			u.say(r.text, r.err)
			reload()
		case events := <-keys:
			for _, e := range events {
				if u.handle(e) {
					return
				}
				c := u.request
				if u.request = nil; c == nil {
					continue
				}
				if !c.screen {
					go func() { results <- result{c.done, c.run()} }()
					continue
				}
				if err := t.lend(c); err != nil {
					u.say("", err)
				}
				select { // un Ctrl+C destiné à l'agent ne ferme pas la carte
				case <-interrupt:
				default:
				}
				reload()
				break // les touches suivantes étaient tapées pour l'agent
			}
			handled <- struct{}{}
		}
	}
}
