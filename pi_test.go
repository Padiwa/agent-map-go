package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	piUser   = `{"type":"message","timestamp":"2026-01-02T03:04:05Z","message":{"role":"user","content":[{"type":"text","text":"Corrige\nle bug"}],"timestamp":1}}`
	piTool   = `{"type":"message","message":{"role":"assistant","model":"m1","stopReason":"toolUse","usage":{"totalTokens":1200},"content":[{"type":"text","text":"Je regarde"},{"type":"toolCall","id":"c1","name":"read","arguments":{"path":"/a/main.go","limit":5}}]}}`
	piResult = `{"type":"message","message":{"role":"toolResult","toolCallId":"c1","toolName":"read","content":[]}}`
	piStop   = `{"type":"message","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"Fini"}]}}`
	piAsk    = `{"type":"message","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"toolCall","id":"c2","name":"ask_user_question","arguments":{"questions":[]}}]}}`
	piAnswer = `{"type":"message","message":{"role":"toolResult","toolCallId":"c2","toolName":"ask_user_question","content":[]}}`
	piError  = `{"type":"message","message":{"role":"assistant","stopReason":"error","errorMessage":"x","content":[]}}`
	piAbort  = `{"type":"message","message":{"role":"assistant","stopReason":"aborted","content":[]}}`
	piTodo   = `{"type":"message","message":{"role":"toolResult","toolCallId":"c3","toolName":"todo","details":{"tasks":[{"id":1,"subject":"Un","status":"completed"},{"id":2,"subject":"Deux","status":"in_progress"},{"id":3,"subject":"Non","status":"deleted"}]}}}`
)

func newPiHistory(lines ...string) *piHistory {
	h := &piHistory{}
	for _, l := range lines {
		h.add([]byte(l))
	}
	return h
}

func TestPiStatus(t *testing.T) {
	tests := []struct {
		name   string
		lines  []string
		status string
		failed bool
	}{
		{"vide", nil, "idle", false},
		{"demande envoyée", []string{piUser}, "busy", false},
		{"outil en cours", []string{piUser, piTool}, "busy", false},
		{"outil terminé", []string{piUser, piTool, piResult}, "busy", false},
		{"réponse finie", []string{piUser, piTool, piResult, piStop}, "idle", false},
		{"question posée", []string{piUser, piAsk}, "waiting", false},
		{"question répondue", []string{piUser, piAsk, piAnswer}, "busy", false},
		{"interrompue", []string{piUser, piAbort}, "idle", false},
		{"erreur", []string{piUser, piError}, "idle", true},
		{"relance après erreur", []string{piUser, piError, piUser}, "busy", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if h := newPiHistory(tt.lines...); h.status() != tt.status || h.failed != tt.failed {
				t.Errorf("état = %s, échec = %v", h.status(), h.failed)
			}
		})
	}
}

func TestPiActivity(t *testing.T) {
	h := newPiHistory(
		`{"type":"model_change","modelId":"m0"}`,
		`{"type":"thinking_level_change","thinkingLevel":"high"}`,
		`{"type":"session_info","name":"Mon bug"}`,
		piUser, piTool, piResult, piTodo, `{"type":"inconnu"}`, `pas du JSON`)
	want := Activity{Prompt: "Corrige le bug", Reply: "Je regarde", Tool: "read main.go", Tools: []string{"read main.go"},
		Title: "Mon bug", Model: "m1", Effort: "high", Context: 1200, Last: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Tasks: []Task{{ID: "1", Name: "Un", Status: "completed"}, {ID: "2", Name: "Deux", Status: "in_progress"}}}
	if !reflect.DeepEqual(h.Activity, want) {
		t.Errorf("Activity = %+v\nattendu    %+v", h.Activity, want)
	}
}

// piDir enregistre des sessions : nom → dossier de travail et ancienneté.
func piDir(t *testing.T, procs []process, err error, now time.Time, files map[string]time.Duration) *piSource {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", dir)
	p := newPiSource()
	p.processes = func(string) ([]process, error) { return procs, err }
	for name, age := range files {
		cwd, id, _ := strings.Cut(name, ":")
		path := filepath.Join(dir, cwd, id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		content := `{"type":"session","version":3,"id":"` + id + `","cwd":"/` + cwd + `","timestamp":"2026-01-01T00:00:00Z"}` + "\n" + piUser + "\n"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestPiMatchesProcesses(t *testing.T) {
	now := time.Now()
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	p := piDir(t, []process{
		{1, "/seul", ago(60), nil},
		{2, "/double", ago(60), nil}, {3, "/double", ago(20), nil},
		{4, "/neuf", ago(1), nil},
	}, nil, now, map[string]time.Duration{
		"seul:s-recent": time.Minute, "seul:s-ancien": 5 * time.Minute,
		"double:d1": time.Minute, "double:d2": 30 * time.Minute,
		"neuf:avant":    time.Hour, // antérieure à l'ouverture
		"ferme:absente": time.Minute,
	})
	got := map[string]Session{}
	for _, s := range p.sessions() {
		got[s.key()] = s
	}
	if len(got) != 4 {
		t.Fatalf("sessions = %v", got)
	}
	if s := got["s-recent"]; s.PID != 1 || s.Status != "busy" || s.Agent != "pi" || s.Cwd != "/seul" || s.Name != "session cent" {
		t.Errorf("seul = %+v", s)
	}
	for _, id := range []string{"d1", "d2"} {
		if s, ok := got[id]; !ok || s.PID != 0 {
			t.Errorf("%s = %+v, %v", id, s, ok)
		}
	}
	if s := got["pi-4"]; s.Status != "new" || s.Cwd != "/neuf" {
		t.Errorf("neuf = %+v", s)
	}
}

func TestRecentClosed(t *testing.T) {
	now := time.Now()
	files := map[string]time.Duration{"a:ouverte": time.Minute, "a:fermee": 2 * time.Hour, "b:autre": 5 * time.Hour, "b:vieille": 48 * time.Hour}
	for _, procsErr := range []error{nil, errors.New("pas de /proc")} {
		var procs []process
		if procsErr == nil {
			procs = []process{{1, "/a", now.Add(-time.Hour), nil}}
		}
		p := piDir(t, procs, procsErr, now, files)
		p.keep = 24 * time.Hour
		got := map[string]string{}
		for _, s := range p.sessions() {
			got[s.key()] = s.Status
			if s.Activity.Prompt == "" {
				t.Errorf("%s : détails absents", s.key())
			}
		}
		if want := map[string]string{"ouverte": "busy", "fermee": "closed", "autre": "closed"}; !reflect.DeepEqual(got, want) {
			t.Errorf("sessions = %v, attendu %v", got, want)
		}
	}
	p := piDir(t, nil, nil, now, files) // aucun pi ouvert
	p.keep = 24 * time.Hour
	if list := p.sessions(); len(list) != 3 {
		t.Errorf("sans processus : %+v", list)
	}
}

func TestParseAge(t *testing.T) {
	for in, want := range map[string]time.Duration{"30m": 30 * time.Minute, "12h": 12 * time.Hour, "7d": 168 * time.Hour, "7j": 168 * time.Hour,
		"": 0, "d": 0, "7": 0, "0d": 0, "-2d": 0, "7dd": 0, "999999999d": 0, "demain": 0} {
		if got, err := parseAge(in); got != want || (err == nil) != (want > 0) {
			t.Errorf("parseAge(%q) = %v, %v", in, got, err)
		}
	}
}

func TestPiWithoutProcessList(t *testing.T) {
	p := piDir(t, nil, errors.New("pas de /proc"), time.Now(), map[string]time.Duration{"a:recente": time.Minute, "a:ancienne": time.Hour})
	if list := p.sessions(); len(list) != 1 || list[0].SessionID != "recente" {
		t.Errorf("sessions = %+v", list)
	}
}

func TestSources(t *testing.T) {
	fakeClaude(t, `echo '[{"sessionId":"c1","name":"un","cwd":"/a","status":"idle"}]'`)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	src := newSources(0)
	src.opencode.db = filepath.Join(t.TempDir(), "absente.db")
	src.pi = piDir(t, []process{{1, "/a", time.Now().Add(-time.Hour), nil}}, nil, time.Now(), map[string]time.Duration{"a:p1": time.Minute})
	s := src.load(false)
	if s.err != nil || len(s.list) != 2 || s.list[0].Agent != "claude" || s.list[1].Agent != "pi" {
		t.Fatalf("load = %+v", s)
	}
	text := plain(draw(s.list, 120, false, "*", "", byState).lines)
	for _, want := range []string{" Agents ", " claude  un  a fini", " pi  session p1  travaille ?"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q absent de :\n%s", want, text)
		}
	}
	fakeClaude(t, "exit 1") // une panne de claude garde sa dernière liste
	if s := src.load(false); s.err == nil || len(s.list) != 2 {
		t.Errorf("après une panne : %+v", s)
	}
	t.Setenv("PATH", t.TempDir()) // pi sans Claude Code
	src.claude = nil
	if s := src.load(false); s.err != nil || len(s.list) != 1 {
		t.Errorf("sans claude : %+v", s)
	}
	src.pi.dir = filepath.Join(t.TempDir(), "absent")
	src.pi.processes = func(string) ([]process, error) { return nil, nil }
	if s := src.load(false); !errors.Is(s.err, errNoClaude) || len(s.list) != 0 {
		t.Errorf("sans aucun agent : %+v", s)
	}
}

func TestGitBranch(t *testing.T) {
	repo := t.TempDir()
	if got := gitBranch(repo); got != "" {
		t.Errorf("sans dépôt : %q", got)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for head, want := range map[string]string{"ref: refs/heads/feat/x\n": "feat/x", "0123abcd\n": ""} {
		if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte(head), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := gitBranch(repo); got != want {
			t.Errorf("gitBranch(%q) = %q, attendu %q", head, got, want)
		}
	}
}
