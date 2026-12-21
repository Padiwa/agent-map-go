package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type process struct {
	pid     int
	cwd     string
	started time.Time
	args    []string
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
		cmdline, _ := os.ReadFile(filepath.Join(d, "cmdline"))
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		found = append(found, process{pid, cwd, boot.Add(time.Duration(ticks) * 10 * time.Millisecond), args})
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

// recent borne les sessions affichées quand on ne peut pas voir les processus.
const recent = 30 * time.Minute

// record est une session enregistrée sur le disque, ouverte ou non.
type record struct {
	id, path, name, cwd string
	started, modified   time.Time
}

// openSessions retrouve les sessions ouvertes d'un agent qui ne les annonce pas :
// pour chaque processus, la dernière session modifiée dans son dossier depuis
// son lancement. procsErr indique que les processus sont invisibles.
// Les autres sessions modifiées depuis moins de keep sont ajoutées, fermées.
func openSessions(agent string, procs []process, procsErr error, records []record, keep time.Duration, read func(r record, closed bool) Session) []Session {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b record) int { return b.modified.Compare(a.modified) })
	var list []Session
	used := map[string]bool{}
	if procsErr != nil {
		for _, r := range records {
			if time.Since(r.modified) < recent {
				used[r.id] = true
				list = append(list, read(r, false))
			}
		}
	}
	perDir := map[string]int{}
	for _, p := range procs {
		perDir[p.cwd]++
	}
	procs = slices.Clone(procs)
	slices.SortFunc(procs, func(a, b process) int { return b.started.Compare(a.started) })
	for _, p := range procs {
		i := slices.IndexFunc(records, func(r record) bool {
			return r.cwd == p.cwd && !used[r.id] && r.modified.After(p.started.Add(-2*time.Second))
		})
		if i < 0 { // rien d'enregistré depuis l'ouverture
			list = append(list, Session{ID: agent + "-" + strconv.Itoa(p.pid), Name: "nouvelle session", Agent: agent,
				Cwd: p.cwd, PID: p.pid, StartedAt: p.started.UnixMilli(), Status: StatusNew})
			continue
		}
		used[records[i].id] = true
		s := read(records[i], false)
		if perDir[p.cwd] == 1 { // sinon on ne sait pas quel processus a quelle session
			s.PID = p.pid
		}
		list = append(list, s)
	}
	for _, r := range records {
		if !used[r.id] && time.Since(r.modified) < keep {
			s := read(r, true)
			s.Status, s.State, s.Estimated = StatusClosed, "", false
			list = append(list, s)
		}
	}
	return list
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
