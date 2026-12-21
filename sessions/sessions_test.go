package sessions

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newHistory(lines ...string) *history {
	h := &history{}
	for _, l := range lines {
		h.add([]byte(l))
	}
	return h
}

func TestAddPrompt(t *testing.T) {
	const first = `{"type":"user","message":{"content":"premier"}}`
	tests := []struct{ name, line, want string }{
		{"texte simple", `{"type":"user","message":{"content":"  bonjour\n  toi "}}`, "bonjour toi"},
		{"blocs de texte", `{"type":"user","message":{"content":[{"type":"text","text":"un"},{"type":"text","text":"deux"}]}}`, "un deux"},
		{"résultat d'outil ignoré", `{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}`, "premier"},
		{"sous-agent ignoré", `{"type":"user","isSidechain":true,"message":{"content":"non"}}`, "premier"},
		{"message méta ignoré", `{"type":"user","isMeta":true,"message":{"content":"non"}}`, "premier"},
		{"résumé ignoré", `{"type":"user","isCompactSummary":true,"message":{"content":"non"}}`, "premier"},
		{"balise ignorée", `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`, "premier"},
		{"interruption ignorée", `{"type":"user","message":{"content":"[Request interrupted by user]"}}`, "premier"},
		{"autre type ignoré", `{"type":"system","message":{"content":"non"}}`, "premier"},
		{"JSON invalide ignoré", `{"type":"user",`, "premier"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newHistory(first, tt.line).Prompt; got != tt.want {
				t.Errorf("Prompt = %q, attendu %q", got, tt.want)
			}
		})
	}
}

func TestAddToolAndTimestamp(t *testing.T) {
	h := newHistory(`{"type":"assistant","timestamp":"2026-01-02T03:04:05Z","message":{"content":[{"type":"text","text":"ok"},{"type":"tool_use","name":"Edit","input":{"file_path":"/a/b.go"}}]}}`)
	if h.Tool != "Edit b.go" {
		t.Errorf("Tool = %q", h.Tool)
	}
	if want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC); !h.Last.Equal(want) {
		t.Errorf("Last = %v, attendu %v", h.Last, want)
	}
	h.add([]byte(`{"type":"user","message":{"content":"suite"}}`))
	if h.Tool != "" {
		t.Errorf("un nouveau prompt doit effacer l'outil, obtenu %q", h.Tool)
	}
}

func TestToolLabel(t *testing.T) {
	tests := []struct {
		name string
		in   map[string]any
		want string
	}{
		{"Read", map[string]any{"file_path": "/home/moi/main.go"}, "Read main.go"},
		{"Read", map[string]any{"file_path": `C:\projet\main.go`}, "Read main.go"},
		{"NotebookEdit", map[string]any{"notebook_path": "/x/n.ipynb"}, "NotebookEdit n.ipynb"},
		{"Bash", map[string]any{"command": "go test", "description": "Lance les tests"}, "Bash Lance les tests"},
		{"Bash", map[string]any{"command": "go\n test"}, "Bash go test"},
		{"Grep", map[string]any{"pattern": "TODO"}, "Grep TODO"},
		{"Bash", map[string]any{"command": 42}, "Bash"},
		{"Autre", nil, "Autre"},
	}
	for _, tt := range tests {
		h := newHistory()
		h.tool(tt.name, tt.in)
		if h.Tool != tt.want {
			t.Errorf("tool(%s, %v) = %q, attendu %q", tt.name, tt.in, h.Tool, tt.want)
		}
	}
}

func checkTasks(t *testing.T, h *history, done, total int) {
	t.Helper()
	if d, n := h.Progress(); d != done || n != total {
		t.Errorf("tâches = %d/%d, attendu %d/%d", d, n, done, total)
	}
}

func TestTodoWrite(t *testing.T) {
	h := newHistory()
	todo := func(s string) any { return map[string]any{"status": s} }
	h.tool("TodoWrite", map[string]any{"todos": []any{todo("completed"), todo("in_progress"), todo("completed")}})
	checkTasks(t, h, 2, 3)
	h.tool("TodoWrite", map[string]any{"todos": []any{todo("pending")}})
	checkTasks(t, h, 0, 1)
}

func TestTasks(t *testing.T) {
	h := newHistory()
	update := func(id, status string) {
		h.tool("TaskUpdate", map[string]any{"taskId": id, "status": status})
	}
	for range 3 {
		h.tool("TaskCreate", nil)
	}
	update("1", "completed")
	update("2", "completed")
	update("2", "completed")
	checkTasks(t, h, 2, 3)
	update("1", "")
	checkTasks(t, h, 2, 3)
	update("2", "in_progress")
	checkTasks(t, h, 1, 3)
	update("3", "deleted")
	checkTasks(t, h, 1, 2)
	update("2", "completed")
	checkTasks(t, h, 2, 2)
	h.tool("TaskCreate", nil) // liste finie : une nouvelle commence
	checkTasks(t, h, 0, 1)
}

func TestReaderIncremental(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	r := &reader{logs: map[string]*history{}}
	if got := r.Read("s1"); !reflect.DeepEqual(got, Activity{}) {
		t.Errorf("sans historique : %+v", got)
	}
	project := filepath.Join(dir, "projects", "p")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, "s1.jsonl")
	write := func(s string) {
		t.Helper()
		f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		if got := r.Read("s1").Prompt; got != want {
			t.Errorf("Prompt = %q, attendu %q", got, want)
		}
	}
	write(`{"type":"user","message":{"content":"un"}}` + "\n")
	check("un")
	write(`{"type":"user","message":{"con`) // ligne en cours d'écriture
	check("un")
	write(`tent":"deux"}}` + "\n")
	check("deux")
	check("deux")
}

func TestProjectOf(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "depot")
	sub := filepath.Join(repo, "a", "b")
	for _, d := range []string{filepath.Join(repo, ".git"), sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, cwd := range []string{repo, sub, filepath.Join(repo, ".claude", "worktrees", "essai")} {
		if got := projectOf(cwd); got != repo {
			t.Errorf("projectOf(%q) = %q, attendu %q", cwd, got, repo)
		}
	}
}

// fakeClaude place un faux « claude » seul dans le PATH.
func fakeClaude(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("le faux claude est un script shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestListSessions(t *testing.T) {
	// Le faux claude renvoie ses arguments dans le champ name.
	fakeClaude(t, `echo "[{\"sessionId\":\"s1\",\"status\":\"busy\",\"name\":\"$*\"}]"`)
	for all, args := range map[bool]string{false: "agents --json", true: "agents --json --all"} {
		list, err := listSessions(all)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].SessionID != "s1" || list[0].Status != "busy" || list[0].Name != args {
			t.Errorf("listSessions(%v) = %+v", all, list)
		}
	}
}

func TestListSessionsErrors(t *testing.T) {
	check := func(want string) {
		t.Helper()
		if _, err := listSessions(false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("erreur = %v, attendu %q", err, want)
		}
	}
	fakeClaude(t, "echo 'option inconnue' >&2; exit 1")
	check("option inconnue")
	fakeClaude(t, "echo 'pas du JSON'")
	check("illisible")
	t.Setenv("PATH", t.TempDir())
	check("aucun agent trouvé")
}

func TestAddDetails(t *testing.T) {
	h := newHistory(
		`{"type":"ai-title","aiTitle":"Refonte du panier"}`,
		`{"type":"permission-mode","permissionMode":"auto"}`,
		`{"type":"user","gitBranch":"feat/panier","version":"2.1.0","message":{"content":"vas-y"}}`,
		`{"type":"assistant","effort":"medium","message":{"model":"claude-opus-5-5","usage":{"input_tokens":1,"cache_creation_input_tokens":20,"cache_read_input_tokens":300,"output_tokens":4000},"content":[{"type":"text","text":"C'est\nfait"}]}}`,
		`{"type":"assistant","effort":3,"message":{"model":"<synthetic>","content":[]}}`,
	)
	want := Activity{Prompt: "vas-y", Reply: "C'est fait", Title: "Refonte du panier", Branch: "feat/panier",
		Model: "claude-opus-5-5", Effort: "medium", Mode: "auto", Version: "2.1.0", Context: 4321}
	if !reflect.DeepEqual(h.Activity, want) {
		t.Errorf("Activity = %+v\nattendu    %+v", h.Activity, want)
	}
}

func TestTaskNumberFromResult(t *testing.T) {
	h := newHistory(
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"u1","name":"TaskCreate","input":{"subject":"Écrire"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"u1","content":"Task #7 created successfully: Écrire"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"u2","name":"TaskUpdate","input":{"taskId":"7","status":"completed"}}]}}`,
	)
	checkTasks(t, h, 1, 1)
	if h.Tasks[0].Name != "Écrire" {
		t.Errorf("tâche = %+v", h.Tasks[0])
	}
}

func TestToolsKeepsLast(t *testing.T) {
	h := newHistory()
	for i := range maxTools + 3 {
		h.tool("Outil"+strconv.Itoa(i), nil)
	}
	if len(h.Tools) != maxTools || h.Tools[0] != "Outil3" {
		t.Errorf("Tools = %v", h.Tools)
	}
}

func TestClosedSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	id := func(n string) string { return "0000000" + n + "-0000-4000-8000-000000000000" }
	write := func(name, content string, age time.Duration) {
		path := filepath.Join(dir, "projects", "-a", name+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Now().Add(-age), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	talk := `{"type":"user","cwd":"/a","message":{"content":"Corrige"}}
{"type":"user","cwd":"/a/sous-dossier","message":{"content":"Continue"}}
{"type":"ai-title","aiTitle":"Correction"}
`
	write(id("1"), talk, time.Hour)
	write(id("2"), talk, time.Minute)                    // encore ouverte
	write(id("3"), talk, 48*time.Hour)                   // trop ancienne
	write(id("4"), `{"type":"user","cwd":"/a"}`+"\n", 0) // rien demandé
	write("agent-1", talk, 0)                            // sous-agent
	r := &reader{logs: map[string]*history{}}
	open := []Session{{SessionID: id("2")}}
	got := r.closed(open, 24*time.Hour)
	if len(got) != 1 || got[0].SessionID != id("1") {
		t.Fatalf("sessions fermées = %+v", got)
	}
	if s := got[0]; s.Cwd != "/a" || s.Name != "Correction" || s.Status != "closed" || s.Agent != "claude" || s.Activity.Prompt != "Continue" {
		t.Errorf("session = %+v", s)
	}
	if got := r.closed(open, 0); got != nil {
		t.Errorf("sans --recent : %+v", got)
	}
}
