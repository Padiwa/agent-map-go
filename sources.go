package main

import "errors"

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
	logs   *Reader
	pi     *piSource
	claude []Session // dernière liste reçue, gardée en cas d'erreur
}

func newSources() *sources {
	return &sources{logs: &Reader{logs: map[string]*history{}}, pi: newPiSource()}
}

func (s *sources) load(all bool) snapshot {
	list, err := listSessions(all)
	switch {
	case err == nil:
		for i := range list {
			list[i].Agent = "claude"
			list[i].Activity = s.logs.Read(list[i].SessionID)
		}
		s.claude = list
	case errors.Is(err, errNoClaude) && s.pi.installed(): // pi peut s'utiliser sans Claude Code
		err = nil
	}
	merged := append(append([]Session(nil), s.claude...), s.pi.sessions()...)
	for i := range merged {
		merged[i].Project = projectOf(merged[i].Cwd)
		if merged[i].Activity.Branch == "" {
			merged[i].Activity.Branch = gitBranch(merged[i].Project)
		}
	}
	return snapshot{merged, err}
}
