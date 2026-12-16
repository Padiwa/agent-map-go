package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// piRecent borne les sessions affichées quand on ne peut pas voir les processus.
const piRecent = 30 * time.Minute

// piSource lit les sessions de pi (https://pi.dev/docs/latest/session-format).
// pi n'annonce pas ses sessions ouvertes : on part des processus « pi » et on
// retrouve leur fichier d'après leur dossier.
type piSource struct {
	dir       string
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

type piFile struct {
	path     string
	modified time.Time
	header   piHeader
}

// files liste les sessions enregistrées, de la plus récente à la plus ancienne.
func (p *piSource) files() []piFile {
	var files []piFile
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
			files = append(files, piFile{path, info.ModTime(), h})
		}
	}
	slices.SortStableFunc(files, func(a, b piFile) int { return b.modified.Compare(a.modified) })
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
	if err == nil && len(procs) == 0 {
		return nil
	}
	files := p.files()
	var list []Session
	if err != nil { // processus invisibles sur ce système
		for _, f := range files {
			if time.Since(f.modified) < piRecent {
				list = append(list, p.session(f))
			}
		}
		return list
	}
	perDir := map[string]int{}
	for _, proc := range procs {
		perDir[proc.cwd]++
	}
	used := map[string]bool{}
	slices.SortFunc(procs, func(a, b process) int { return b.started.Compare(a.started) })
	for _, proc := range procs {
		i := slices.IndexFunc(files, func(f piFile) bool {
			return f.header.Cwd == proc.cwd && !used[f.path] && f.modified.After(proc.started.Add(-2*time.Second))
		})
		if i < 0 { // rien d'enregistré depuis l'ouverture
			list = append(list, Session{ID: "pi-" + strconv.Itoa(proc.pid), Name: "nouvelle session", Agent: "pi",
				Cwd: proc.cwd, PID: proc.pid, StartedAt: proc.started.UnixMilli(), Status: "new"})
			continue
		}
		used[files[i].path] = true
		s := p.session(files[i])
		if perDir[proc.cwd] == 1 { // sinon on ne sait pas quel processus a quelle session
			s.PID = proc.pid
		}
		list = append(list, s)
	}
	return list
}

func (p *piSource) session(f piFile) Session {
	h := p.logs[f.path]
	if h == nil {
		h = &piHistory{tail: tail{file: f.path}}
		p.logs[f.path] = h
	}
	h.each(h.add)
	s := Session{SessionID: f.header.ID, Name: h.Title, Agent: "pi", Cwd: f.header.Cwd, Estimated: true,
		StartedAt: f.header.Timestamp.UnixMilli(), Status: h.status(), Activity: h.snapshot()}
	if h.failed {
		s.State = "failed"
	}
	if s.Name == "" {
		s.Name = "session " + f.header.ID[max(0, len(f.header.ID)-4):]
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
