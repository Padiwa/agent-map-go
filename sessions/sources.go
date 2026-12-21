package sessions

import (
	"errors"
	"slices"
	"time"
)

// Snapshot est le résultat d'un chargement. Sessions peut être remplie même
// quand Err est renseignée : un agent en panne n'empêche pas de lire les autres.
type Snapshot struct {
	Sessions []Session
	Err      error
}

// AgentName donne le nom d'un agent à afficher, à partir de Session.Agent.
func AgentName(agent string) string {
	if agent == AgentClaude {
		return "Claude Code"
	}
	return agent
}

// Sources réunit les sessions de tous les agents. Elle garde ce qu'elle a déjà
// lu, pour ne relire que ce qui est nouveau : réutilise la même d'un chargement
// à l'autre. Elle ne doit servir qu'à une goroutine à la fois.
type Sources struct {
	logs     *reader
	pi       *piSource
	opencode *opencodeSource
	claude   []Session // dernière liste reçue, gardée en cas d'erreur
	keep     time.Duration
}

// NewSources prépare la lecture ; keep est l'ancienneté maximale des sessions
// fermées à donner (0 : seulement les sessions ouvertes).
func NewSources(keep time.Duration) *Sources {
	s := &Sources{logs: &reader{logs: map[string]*history{}}, pi: newPiSource(), opencode: newOpencodeSource(), keep: keep}
	s.pi.keep, s.opencode.keep = keep, keep
	return s
}

func closedLast(s Session) int {
	if s.Status == StatusClosed {
		return 1
	}
	return 0
}

// Load lit les sessions de tous les agents installés, avec leur activité. Avec
// all, les sessions d'arrière-plan terminées de Claude Code sont incluses.
func (s *Sources) Load(all bool) Snapshot {
	list, err := listSessions(all)
	switch {
	case err == nil:
		for i := range list {
			list[i].Agent = AgentClaude
			list[i].Activity = s.logs.Read(list[i].SessionID)
		}
		s.claude = append(list, s.logs.closed(list, s.keep)...)
	case errors.Is(err, errNoClaude) && (s.pi.installed() || s.opencode.installed()): // Claude Code est facultatif
		err = nil
	}
	opencode, opencodeErr := s.opencode.sessions()
	if err == nil {
		err = opencodeErr
	}
	merged := slices.Concat(s.claude, s.pi.sessions(), opencode)
	slices.SortStableFunc(merged, func(a, b Session) int { // les projets actifs d'abord
		return closedLast(a) - closedLast(b)
	})
	for i := range merged {
		merged[i].Project = projectOf(merged[i].Cwd)
		if merged[i].Activity.Branch == "" {
			merged[i].Activity.Branch = gitBranch(merged[i].Project)
		}
	}
	return Snapshot{merged, err}
}
