// agent-map-go : carte mentale des sessions Claude Code, pi et opencode, dans le terminal.
// La carte ne modifie aucune session : seules les touches o, n et x agissent sur les agents.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
	"golang.org/x/term"
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const none = " Aucune session ouverte sur cette machine."

func main() {
	once := flag.Bool("once", false, "print the map once and exit")
	all := flag.Bool("all", false, "include Claude Code's completed background sessions")
	var keep time.Duration
	flag.Func("recent", "add sessions closed less than this `duration` ago (30m, 12h, 7d...)", func(s string) (err error) {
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
	src := sessions.NewSources(keep)
	out := int(os.Stdout.Fd())

	if *once || !term.IsTerminal(out) {
		s := src.Load(*all)
		if s.Err != nil {
			fmt.Fprintln(os.Stderr, s.Err)
			if len(s.Sessions) == 0 {
				os.Exit(1)
			}
		}
		cols, _, err := term.GetSize(out)
		if err != nil {
			cols = 100
		}
		lines := []string{none}
		if len(s.Sessions) > 0 {
			lines = draw(s.Sessions, cols, false, "▶", "", byState).lines
		}
		fmt.Println(fit(cols, header(s.Sessions)...) + "\n\n" + strings.Join(lines, "\n"))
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
