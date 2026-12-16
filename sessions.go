package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Valeurs de Session.Status. Les trois premières viennent de Claude Code.
const (
	statusWaiting = "waiting"
	statusBusy    = "busy"
	statusIdle    = "idle"
	statusClosed  = "closed"
	statusNew     = "new"     // ouverte, rien d'enregistré
	statusUnknown = "unknown" // ouverte, détails illisibles
)

// Valeurs de Session.State, données par Claude Code pour l'arrière-plan.
const (
	stateFailed  = "failed"
	stateBlocked = "blocked"
	stateWorking = "working"
	stateStopped = "stopped"
)

// Session est une session d'agent. Les champs JSON sont ceux de « claude agents --json ».
type Session struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	Cwd        string `json:"cwd"`
	State      string `json:"state"`
	Status     string `json:"status"`
	WaitingFor string `json:"waitingFor"`
	StartedAt  int64  `json:"startedAt"`
	Kind       string `json:"kind"`
	PID        int    `json:"pid"`

	Agent     string   `json:"-"` // « claude », « pi » ou « opencode »
	Estimated bool     `json:"-"` // état déduit des fichiers, pas fourni par l'agent
	Project   string   `json:"-"`
	Activity  Activity `json:"-"`
}

// key identifie une session d'un chargement à l'autre.
func (s Session) key() string {
	if s.SessionID != "" {
		return s.SessionID
	}
	return s.ID
}

func (s Session) title() string {
	for _, t := range []string{clean(s.Name), s.ID, cut(s.SessionID, 9)} {
		if t != "" {
			return t
		}
	}
	return "sans nom"
}

// errNoClaude n'est montrée que si aucun autre agent n'est installé.
var errNoClaude = errors.New("aucun agent trouvé : installe Claude Code, pi ou opencode")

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
		return nil, errNoClaude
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
	Prompt, Reply, Tool string
	Title, Branch       string
	Model, Effort, Mode string
	Version             string
	Context             int // tokens du dernier échange
	Tasks               []Task
	Tools               []string // les derniers outils, du plus ancien au plus récent
	Last                time.Time
}

type Task struct {
	ID, Name, Status string
	use              string // appel d'outil qui a créé la tâche
}

func (a Activity) progress() (done, total int) {
	for _, t := range a.Tasks {
		if t.Status == "completed" {
			done++
		}
	}
	return done, len(a.Tasks)
}

const (
	maxText  = 2000
	maxTools = 8
)

type history struct {
	Activity
	tail
	seq int    // numéro de la dernière tâche créée
	cwd string // dossier de départ, où la session peut être reprise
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

// snapshot copie les listes : l'affichage les lit pendant que la lecture continue.
func (a Activity) snapshot() Activity {
	a.Tasks, a.Tools = slices.Clone(a.Tasks), slices.Clone(a.Tools)
	return a
}

func (r *Reader) Read(id string) Activity {
	if id == "" {
		return Activity{}
	}
	h := r.logs[id]
	if h == nil {
		h = &history{}
		r.logs[id] = h
	}
	if h.file == "" {
		h.file = findLog(id)
	}
	if h.file == "" {
		return h.snapshot()
	}
	h.each(h.add)
	return h.snapshot()
}

// closed liste les sessions modifiées depuis moins de keep que Claude Code
// n'annonce plus : il ne donne que celles qui sont ouvertes.
func (r *Reader) closed(announced []Session, keep time.Duration) (list []Session) {
	if keep == 0 {
		return nil
	}
	paths, _ := filepath.Glob(filepath.Join(configDir(), "projects", "*", "*.jsonl"))
	for _, path := range paths {
		id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		info, err := os.Stat(path)
		if err != nil || time.Since(info.ModTime()) >= keep || !claudeID.MatchString(id) ||
			slices.ContainsFunc(announced, func(s Session) bool { return s.SessionID == id }) {
			continue
		}
		a := r.Read(id)
		if a.Prompt == "" { // ouverte puis fermée sans rien demander
			continue
		}
		list = append(list, Session{SessionID: id, Name: a.Title, Agent: "claude", Cwd: r.logs[id].cwd, Status: statusClosed, Activity: a})
	}
	return list
}

var claudeID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

type block struct {
	Type  string         `json:"type"`
	Text  string         `json:"text"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`

	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

var taskID = regexp.MustCompile(`Task #(\d+)`)

func set(dst *string, v string) {
	if v = clean(v); v != "" {
		*dst = v
	}
}

func (h *history) add(line []byte) {
	var e struct {
		Type             string    `json:"type"`
		Timestamp        time.Time `json:"timestamp"`
		IsSidechain      bool      `json:"isSidechain"`
		IsMeta           bool      `json:"isMeta"`
		IsCompactSummary bool      `json:"isCompactSummary"`
		AITitle          string    `json:"aiTitle"`
		Cwd              string    `json:"cwd"`
		GitBranch        string    `json:"gitBranch"`
		Version          string    `json:"version"`
		Effort           string    `json:"effort"`
		PermissionMode   string    `json:"permissionMode"`
		Message          struct {
			Content json.RawMessage `json:"content"`
			Model   string          `json:"model"`
			Usage   struct {
				Input  int `json:"input_tokens"`
				Create int `json:"cache_creation_input_tokens"`
				Read   int `json:"cache_read_input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	// Un champ qui change de type est ignoré, le reste de la ligne est gardé.
	var badField *json.UnmarshalTypeError
	if err := json.Unmarshal(line, &e); (err != nil && !errors.As(err, &badField)) || e.IsSidechain {
		return
	}
	switch e.Type {
	case "ai-title":
		set(&h.Title, e.AITitle)
		return
	case "permission-mode":
		set(&h.Mode, e.PermissionMode)
		return
	case "user", "assistant":
	default:
		return
	}
	if h.cwd == "" {
		h.cwd = e.Cwd
	}
	set(&h.Branch, e.GitBranch)
	set(&h.Version, e.Version)
	set(&h.Mode, e.PermissionMode)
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
			switch b.Type {
			case "text":
				text += " " + b.Text
			case "tool_result":
				h.numberTask(b)
			}
		}
		text = clean(text)
		if text != "" && !e.IsMeta && !e.IsCompactSummary &&
			!strings.HasPrefix(text, "<") && !strings.HasPrefix(text, "[Request interrupted") {
			h.Prompt, h.Reply, h.Tool = cut(text, maxText), "", ""
		}
		return
	}
	if m := e.Message; m.Model != "" && m.Model != "<synthetic>" {
		set(&h.Model, m.Model)
		set(&h.Effort, e.Effort)
		if n := m.Usage.Input + m.Usage.Create + m.Usage.Read + m.Usage.Output; n > 0 {
			h.Context = n
		}
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			set(&h.Reply, cut(clean(b.Text), maxText))
		case "tool_use":
			h.tool(b.Name, b.Input)
			if b.Name == "TaskCreate" {
				h.Tasks[len(h.Tasks)-1].use = b.ID
			}
		}
	}
}

// numberTask donne à une tâche le numéro annoncé dans le résultat de sa création.
func (h *history) numberTask(b block) {
	if b.ToolUseID == "" {
		return
	}
	for i := range h.Tasks {
		if h.Tasks[i].use != b.ToolUseID {
			continue
		}
		if m := taskID.FindSubmatch(b.Content); m != nil {
			h.Tasks[i].ID = string(m[1])
			if n, err := strconv.Atoi(h.Tasks[i].ID); err == nil {
				h.seq = n
			}
		}
	}
}

func (h *history) tool(name string, in map[string]any) {
	str := func(k string) string { return argument(in, k) }
	switch name {
	case "TodoWrite":
		todos, _ := in["todos"].([]any)
		h.Tasks = nil
		for _, t := range todos {
			m, _ := t.(map[string]any)
			name, _ := m["content"].(string)
			status, _ := m["status"].(string)
			h.Tasks = append(h.Tasks, Task{Name: clean(name), Status: status})
		}
	case "TaskCreate":
		if done, total := h.progress(); done == total { // liste finie : on repart de zéro
			h.Tasks = nil
		}
		h.seq++ // provisoire, corrigé par numberTask
		h.Tasks = append(h.Tasks, Task{ID: strconv.Itoa(h.seq), Name: clean(str("subject")), Status: "pending"})
	case "TaskUpdate":
		i := slices.IndexFunc(h.Tasks, func(t Task) bool { return t.ID != "" && t.ID == str("taskId") })
		if i < 0 {
			return
		}
		set(&h.Tasks[i].Name, str("subject"))
		if status := str("status"); status == "deleted" {
			h.Tasks = slices.Delete(h.Tasks, i, i+1)
		} else {
			set(&h.Tasks[i].Status, status)
		}
	default:
		h.use(toolLabel(name, in))
	}
}

// use note l'outil en cours et garde les derniers.
func (a *Activity) use(label string) {
	a.Tool = label
	a.Tools = append(a.Tools, label)
	if len(a.Tools) > maxTools {
		a.Tools = slices.Delete(a.Tools, 0, len(a.Tools)-maxTools)
	}
}

// argument lit un argument d'outil, vide s'il manque ou n'est pas un texte.
func argument(in map[string]any, key string) string {
	s, _ := in[key].(string)
	return s
}

func toolLabel(name string, in map[string]any) string {
	for _, k := range []string{"file_path", "filePath", "notebook_path"} {
		if p := argument(in, k); p != "" {
			return name + " " + clean(p[strings.LastIndexAny(p, `\/`)+1:])
		}
	}
	for _, k := range []string{"description", "command", "pattern", "query", "url"} {
		if v := clean(argument(in, k)); v != "" {
			return name + " " + cut(v, 200)
		}
	}
	if p := argument(in, "path"); p != "" {
		return name + " " + clean(p[strings.LastIndexAny(p, `\/`)+1:])
	}
	return name
}
