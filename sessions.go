package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Session est une entrée de « claude agents --json ».
type Session struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Cwd        string `json:"cwd"`
	State      string `json:"state"`
	Status     string `json:"status"`
	WaitingFor string `json:"waitingFor"`
	StartedAt  int64  `json:"startedAt"`

	Project  string   `json:"-"`
	Activity Activity `json:"-"`
}

func listSessions(all bool) ([]Session, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	args := []string{"agents", "--json"}
	if all {
		args = append(args, "--all")
	}
	cmd := exec.CommandContext(ctx, "claude", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("commande « claude » introuvable dans ce terminal")
	}
	if err != nil {
		msg := clean(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg + " (essaie : claude update)")
	}
	var list []Session
	if json.Unmarshal(out, &list) != nil {
		return nil, errors.New("réponse illisible de « claude agents --json »")
	}
	return list, nil
}

var worktree = regexp.MustCompile(`[\\/]\.claude[\\/]worktrees[\\/].*$`)

// projectOf remonte au dépôt git, et rattache les worktrees de Claude à leur projet.
func projectOf(cwd string) string {
	root := worktree.ReplaceAllString(cwd, "")
	for d := root; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return root
		}
	}
}

// Activity résume l'historique d'une session. Ce format n'est pas documenté :
// si un champ change, le détail disparaît mais la carte reste.
type Activity struct {
	Prompt, Tool string
	Done, Total  int
	Last         time.Time
}

type history struct {
	Activity
	file string
	pos  int64
	rest []byte
	done map[string]bool
}

// Reader garde la position de lecture pour ne relire que ce qui est nouveau.
type Reader struct{ logs map[string]*history }

func configDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func findLog(id string) string {
	base := filepath.Join(configDir(), "projects")
	dirs, _ := os.ReadDir(base)
	for _, d := range dirs {
		f := filepath.Join(base, d.Name(), id+".jsonl")
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	return ""
}

func (r *Reader) Read(id string) Activity {
	if id == "" {
		return Activity{}
	}
	h := r.logs[id]
	if h == nil {
		h = &history{done: map[string]bool{}}
		r.logs[id] = h
	}
	if h.file == "" {
		h.file = findLog(id)
	}
	if h.file == "" {
		return h.Activity
	}
	f, err := os.Open(h.file)
	if err != nil {
		return h.Activity
	}
	defer f.Close()
	if _, err := f.Seek(h.pos, io.SeekStart); err != nil {
		return h.Activity
	}
	buf := make([]byte, 1<<20)
	for {
		n, err := f.Read(buf)
		h.pos += int64(n)
		h.rest = append(h.rest, buf[:n]...)
		if end := bytes.LastIndexByte(h.rest, '\n'); end >= 0 {
			for _, line := range bytes.Split(h.rest[:end], []byte{'\n'}) {
				h.add(line)
			}
			h.rest = append([]byte(nil), h.rest[end+1:]...)
		}
		if err != nil || n == 0 {
			break
		}
	}
	h.Done = min(len(h.done), h.Total)
	return h.Activity
}

type block struct {
	Type  string         `json:"type"`
	Text  string         `json:"text"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

func (h *history) add(line []byte) {
	var e struct {
		Type             string    `json:"type"`
		Timestamp        time.Time `json:"timestamp"`
		IsSidechain      bool      `json:"isSidechain"`
		IsMeta           bool      `json:"isMeta"`
		IsCompactSummary bool      `json:"isCompactSummary"`
		Message          struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.IsSidechain || (e.Type != "user" && e.Type != "assistant") {
		return
	}
	if !e.Timestamp.IsZero() {
		h.Last = e.Timestamp
	}
	var text string
	var blocks []block
	if json.Unmarshal(e.Message.Content, &text) != nil {
		_ = json.Unmarshal(e.Message.Content, &blocks)
	}
	if e.Type == "user" {
		for _, b := range blocks {
			if b.Type == "text" {
				text += " " + b.Text
			}
		}
		text = clean(text)
		if text != "" && !e.IsMeta && !e.IsCompactSummary &&
			!strings.HasPrefix(text, "<") && !strings.HasPrefix(text, "[Request interrupted") {
			h.Prompt, h.Tool = cut(text, 200), ""
		}
		return
	}
	for _, b := range blocks {
		if b.Type == "tool_use" {
			h.tool(b.Name, b.Input)
		}
	}
}

func (h *history) tool(name string, in map[string]any) {
	str := func(k string) string { s, _ := in[k].(string); return s }
	switch name {
	case "TodoWrite":
		todos, _ := in["todos"].([]any)
		h.Total, h.done = len(todos), map[string]bool{}
		for i, t := range todos {
			if m, _ := t.(map[string]any); m["status"] == "completed" {
				h.done[string(rune(i))] = true
			}
		}
	case "TaskCreate":
		if h.Total > 0 && len(h.done) >= h.Total { // liste finie : on repart de zéro
			h.Total, h.done = 0, map[string]bool{}
		}
		h.Total++
	case "TaskUpdate":
		switch id := str("taskId"); str("status") {
		case "":
		case "completed":
			h.done[id] = true
		case "deleted":
			delete(h.done, id)
			h.Total = max(0, h.Total-1)
		default:
			delete(h.done, id)
		}
	default:
		for _, k := range []string{"file_path", "notebook_path"} {
			if p := str(k); p != "" {
				h.Tool = name + " " + clean(p[strings.LastIndexAny(p, `\/`)+1:])
				return
			}
		}
		h.Tool = name
		for _, k := range []string{"description", "command", "pattern", "query", "url"} {
			if v := clean(str(k)); v != "" {
				h.Tool += " " + cut(v, 200)
				return
			}
		}
	}
}
