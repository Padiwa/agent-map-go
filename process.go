package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type process struct {
	pid     int
	cwd     string
	started time.Time
}

// findProcesses cherche les processus d'après leur nom. Elle passe par /proc,
// donc Linux seulement : ailleurs elle renvoie une erreur.
func findProcesses(name string) ([]process, error) {
	boot, err := bootTime()
	if err != nil {
		return nil, err
	}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	var found []process
	for _, d := range dirs {
		comm, err := os.ReadFile(filepath.Join(d, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != name {
			continue
		}
		cwd, err := os.Readlink(filepath.Join(d, "cwd"))
		if err != nil { // processus d'un autre utilisateur, ou terminé
			continue
		}
		stat, _ := os.ReadFile(filepath.Join(d, "stat"))
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(fields) < 20 {
			continue
		}
		ticks, _ := strconv.ParseInt(fields[19], 10, 64) // 100 par seconde
		pid, _ := strconv.Atoi(filepath.Base(d))
		found = append(found, process{pid, cwd, boot.Add(time.Duration(ticks) * 10 * time.Millisecond)})
	}
	return found, nil
}

func bootTime() (time.Time, error) {
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, err
	}
	for _, line := range strings.Split(string(stat), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			sec, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return time.Unix(sec, 0), err
		}
	}
	return time.Time{}, errors.New("heure de démarrage introuvable")
}

// gitBranch lit la branche du dépôt, pour les agents qui ne l'enregistrent pas.
func gitBranch(repo string) string {
	head, _ := os.ReadFile(filepath.Join(repo, ".git", "HEAD"))
	branch, _ := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if branch == strings.TrimSpace(string(head)) {
		return "" // pas de branche : commit détaché, worktree ou dossier sans git
	}
	return clean(branch)
}
