package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Padiwa/agent-map-go/sessions"
)

// command est une action demandée par l'utilisateur sur un agent.
type command struct {
	name   string
	args   []string
	dir    string
	screen bool   // prend le terminal jusqu'à sa fin, au lieu de tourner derrière la carte
	done   string // message affiché en cas de réussite
}

// background indique si Claude Code gère la session en arrière-plan.
func background(s sessions.Session) bool {
	return s.Agent == "claude" && s.Kind == "background" && validID(s.ID)
}

// Un identifiant ne doit pas pouvoir passer pour une option.
func validID(id string) bool { return id != "" && !strings.HasPrefix(id, "-") }

// openCommand donne la commande qui ouvre une session, ou la raison de ne pas le faire.
func openCommand(s sessions.Session) (command, error) {
	switch {
	case background(s):
		return command{name: "claude", args: []string{"attach", s.ID}, screen: true}, nil
	case s.Status != sessions.StatusClosed:
		return command{}, errors.New("cette session est déjà ouverte dans un autre terminal")
	case s.Agent == "claude" && validID(s.SessionID):
		return command{name: "claude", args: []string{"--resume", s.SessionID}, dir: s.Cwd, screen: true}, nil
	case s.Agent == "pi" && validID(s.SessionID):
		return command{name: "pi", args: []string{"--session", s.SessionID}, dir: s.Cwd, screen: true}, nil
	case s.Agent == "opencode" && validID(s.SessionID):
		return command{name: "opencode", args: []string{"--session", s.SessionID}, dir: s.Cwd, screen: true}, nil
	}
	return command{}, errors.New("impossible d'ouvrir cette session")
}

// maybeOpen repère un agent ouvert dans le même dossier mais dont on ignore la
// session : c'est peut-être justement celle-ci, reprise sans nouveau message.
func maybeOpen(s sessions.Session, list []sessions.Session) bool {
	return s.Status == sessions.StatusClosed && slices.ContainsFunc(list, func(o sessions.Session) bool {
		return o.Agent == s.Agent && o.Cwd == s.Cwd && o.Status == sessions.StatusNew
	})
}

func stopCommand(s sessions.Session) (command, error) {
	if !background(s) {
		return command{}, errors.New("seules les sessions Claude Code en arrière-plan peuvent être arrêtées d'ici")
	}
	return command{name: "claude", args: []string{"stop", s.ID}, done: "« " + s.Title() + " » est arrêtée"}, nil
}

func startCommand(dir, prompt string) (command, error) {
	dir, err := folder(dir)
	if err != nil {
		return command{}, err
	}
	if prompt = strings.TrimSpace(prompt); prompt == "" {
		return command{}, errors.New("écris une consigne")
	}
	// L'espace évite qu'une consigne comme « stop » ou « --help » soit prise
	// pour une commande ou une option de claude.
	return command{name: "claude", args: []string{"--bg", " " + prompt}, dir: dir, done: "agent lancé dans " + shortPath(dir)}, nil
}

// folder vérifie un dossier saisi à la main, où ~ désigne le dossier personnel.
func folder(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if rest, ok := strings.CutPrefix(dir, "~"); ok && (rest == "" || strings.ContainsAny(rest[:1], `\/`)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, rest)
	}
	if info, err := os.Stat(dir); dir == "" || err != nil || !info.IsDir() {
		return "", errors.New("ce dossier n'existe pas")
	}
	return filepath.Abs(dir)
}

func (c command) explain(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("la commande « %s » est introuvable", c.name)
	}
	return err
}

// run lance une commande qui n'a pas besoin du terminal.
func (c command) run() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.name, c.args...)
	cmd.Dir = c.dir
	// L'agent lancé peut garder la sortie ouverte : on ne l'attend pas.
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	if msg := clean(string(out)); msg != "" && ctx.Err() == nil {
		return errors.New(cut(msg, 300))
	}
	return c.explain(err)
}

// runHere lance une commande dans le terminal et attend sa fin.
func (c command) runHere() error {
	if c.dir != "" {
		if _, err := os.Stat(c.dir); err != nil {
			return errors.New("le dossier de cette session n'existe plus")
		}
	}
	cmd := exec.Command(c.name, c.args...)
	cmd.Dir = c.dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.explain(cmd.Run())
}
