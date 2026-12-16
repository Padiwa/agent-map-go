package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// piSource lit les sessions de pi (https://pi.dev/docs/latest/session-format).
// pi n'annonce pas ses sessions ouvertes : on part des processus « pi » et on
// retrouve leur fichier d'après leur dossier.
type piSource struct {
	dir       string
	keep      time.Duration // ancienneté maximale des sessions fermées à montrer
	processes func(name string) ([]process, error)
	headers   map[string]piHeader
	logs      map[string]*piHistory
}

type piHeader struct {
	Type      string    `json:"type"`
	ID        string    `json:"id"`
	Cwd       string    `json:"cwd"`
	Timestamp time.Time `json:"timestamp"`
}

func newPiSource() *piSource {
	return &piSource{dir: piSessionDir(), processes: findProcesses,
		headers: map[string]piHeader{}, logs: map[string]*piHistory{}}
}

func piSessionDir() string {
	if d := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("PI_CODING_AGENT_DIR"); d != "" {
		return filepath.Join(d, "sessions")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pi", "agent", "sessions")
}

func (p *piSource) installed() bool {
	_, err := os.Stat(p.dir)
	return err == nil
}

// files liste les sessions enregistrées.
func (p *piSource) files() []record {
	var files []record
	for _, pattern := range []string{"*.jsonl", filepath.Join("*", "*.jsonl")} {
		paths, _ := filepath.Glob(filepath.Join(p.dir, pattern))
		for _, path := range paths {
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			h, ok := p.headers[path]
			if !ok {
				if h, ok = readPiHeader(path); !ok {
					continue
				}
				p.headers[path] = h
			}
			files = append(files, record{id: h.ID, path: path, cwd: h.Cwd, started: h.Timestamp, modified: info.ModTime()})
		}
	}
	return files
}

func readPiHeader(path string) (h piHeader, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return h, false
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &h) != nil {
		return h, false
	}
	return h, h.Type == "session" && h.ID != ""
}

func (p *piSource) sessions() []Session {
	procs, err := p.processes("pi")
	if err == nil && len(procs) == 0 && p.keep == 0 {
		return nil
	}
	return openSessions("pi", procs, err, p.files(), p.keep, p.session)
}

func (p *piSource) session(f record, _ bool) Session {
	h := p.logs[f.path]
	if h == nil {
		h = &piHistory{tail: tail{file: f.path}}
		p.logs[f.path] = h
	}
	h.each(h.add)
	s := Session{SessionID: f.id, Name: h.Title, Agent: "pi", Cwd: f.cwd, Estimated: true,
		StartedAt: f.started.UnixMilli(), Status: h.status(), Activity: h.snapshot()}
	if h.failed {
		s.State = "failed"
	}
	if s.Name == "" {
		s.Name = "session " + f.id[max(0, len(f.id)-4):]
	}
	return s
}

type piHistory struct {
	Activity
	tail
	working bool
	failed  bool
	pending map[string]string // outils en cours, par identifiant d'appel
}

func (h *piHistory) status() string {
	for _, name := range h.pending {
		if name == "ask_user_question" {
			return "waiting"
		}
	}
	if h.working {
		return "busy"
	}
	return "idle"
}

func (h *piHistory) add(line []byte) {
	var e struct {
		Type          string    `json:"type"`
		Timestamp     time.Time `json:"timestamp"`
		Name          string    `json:"name"`
		ModelID       string    `json:"modelId"`
		ThinkingLevel string    `json:"thinkingLevel"`
		Message       struct {
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			Model      string          `json:"model"`
			StopReason string          `json:"stopReason"`
			ToolCallID string          `json:"toolCallId"`
			ToolName   string          `json:"toolName"`
			Details    json.RawMessage `json:"details"`
			Usage      struct {
				Total int `json:"totalTokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	var badField *json.UnmarshalTypeError
	if err := json.Unmarshal(line, &e); err != nil && !errors.As(err, &badField) {
		return
	}
	switch e.Type {
	case "session_info":
		set(&h.Title, e.Name)
		return
	case "model_change":
		set(&h.Model, e.ModelID)
		return
	case "thinking_level_change":
		set(&h.Effort, e.ThinkingLevel)
		return
	case "message":
	default:
		return
	}
	m := e.Message
	if m.Role != "system" && !e.Timestamp.IsZero() {
		h.Last = e.Timestamp
	}
	switch m.Role {
	case "user":
		h.working, h.failed, h.pending = true, false, nil
		if text := clean(piText(m.Content)); text != "" && !strings.HasPrefix(text, "<") {
			h.Prompt, h.Reply, h.Tool = cut(text, maxText), "", ""
		}
	case "assistant":
		h.working, h.failed = m.StopReason == "toolUse", m.StopReason == "error"
		h.pending = map[string]string{}
		set(&h.Model, m.Model)
		if m.Usage.Total > 0 {
			h.Context = m.Usage.Total
		}
		set(&h.Reply, cut(clean(piText(m.Content)), maxText))
		for _, b := range piBlocks(m.Content) {
			if b.Type != "toolCall" {
				continue
			}
			if h.working {
				h.pending[b.ID] = b.Name
			}
			if b.Name != "todo" {
				h.use(toolLabel(clean(b.Name), func(k string) string { s, _ := b.Arguments[k].(string); return s }))
			}
		}
	case "toolResult":
		h.working = true
		delete(h.pending, m.ToolCallID)
		if m.ToolName == "todo" {
			h.todo(m.Details)
		}
	}
}

// todo remplace la liste : chaque résultat la contient en entier.
func (h *piHistory) todo(details json.RawMessage) {
	var d struct {
		Tasks *[]struct {
			ID              int
			Subject, Status string
		} `json:"tasks"`
	}
	if json.Unmarshal(details, &d) != nil || d.Tasks == nil {
		return
	}
	h.Tasks = nil
	for _, t := range *d.Tasks {
		if t.Status != "deleted" {
			h.Tasks = append(h.Tasks, Task{ID: strconv.Itoa(t.ID), Name: clean(t.Subject), Status: t.Status})
		}
	}
}

type piBlock struct {
	Type, Text, ID, Name string
	Arguments            map[string]any
}

func piBlocks(content json.RawMessage) (blocks []piBlock) {
	_ = json.Unmarshal(content, &blocks)
	return blocks
}

func piText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []string
	for _, b := range piBlocks(content) {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, " ")
}
