package main

import (
	"errors"
	"slices"
	"time"
)

type snapshot struct {
	list []Session
	err  error
}

func agentName(agent string) string {
	if agent == "claude" || agent == "" {
		return "Claude Code"
	}
	return agent
}

// sources réunit les sessions de tous les agents.
type sources struct {
	logs     *Reader
	pi       *piSource
	opencode *opencodeSource
	claude   []Session // dernière liste reçue, gardée en cas d'erreur
	keep     time.Duration
}

// newSources prépare la lecture ; keep est l'ancienneté maximale des sessions
// fermées à montrer (0 : seulement les sessions ouvertes).
func newSources(keep time.Duration) *sources {
	s := &sources{logs: &Reader{logs: map[string]*history{}}, pi: newPiSource(), opencode: newOpencodeSource(), keep: keep}
	s.pi.keep, s.opencode.keep = keep, keep
	return s
}

func closedLast(s Session) int {
	if s.Status == "closed" {
		return 1
	}
	return 0
}

func (s *sources) load(all bool) snapshot {
	list, err := listSessions(all)
	switch {
	case err == nil:
		for i := range list {
			list[i].Agent = "claude"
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
	return snapshot{merged, err}
}
