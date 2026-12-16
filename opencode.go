package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// opencodeSource lit la base SQLite d'opencode avec la commande sqlite3, en
// lecture seule. « opencode db » existe, mais il est lent et touche à la base.
type opencodeSource struct {
	db        string
	keep      time.Duration // ancienneté maximale des sessions fermées à montrer
	processes func(name string) ([]process, error)

	stamp   string // état des fichiers lors de la dernière lecture
	records []record
	read    map[string]Session
	closed  map[string]Session // sessions fermées : relues seulement si elles changent
}

func newOpencodeSource() *opencodeSource {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	return &opencodeSource{db: filepath.Join(data, "opencode", "opencode.db"), processes: findProcesses, closed: map[string]Session{}}
}

func (o *opencodeSource) installed() bool {
	_, err := os.Stat(o.db)
	return err == nil
}

// Commandes d'opencode qui n'ouvrent pas de session dans leur dossier.
var opencodeTools = []string{"serve", "web", "db", "session", "stats", "export", "import", "models", "auth",
	"providers", "mcp", "agent", "debug", "upgrade", "uninstall", "completion", "plugin", "plug", "github"}

func (o *opencodeSource) sessions() ([]Session, error) {
	procs, procsErr := o.processes("opencode")
	procs = slices.DeleteFunc(procs, func(p process) bool {
		return len(p.args) > 1 && slices.Contains(opencodeTools, p.args[1])
	})
	if !o.installed() || (procsErr == nil && len(procs) == 0 && o.keep == 0) {
		return nil, nil
	}
	err := o.refresh()
	if errors.Is(err, exec.ErrNotFound) {
		list := openSessions("opencode", procs, procsErr, nil, 0, nil)
		for i := range list {
			list[i].Name, list[i].Status = "session opencode", "unknown"
		}
		return list, nil
	}
	shown := map[string]Session{} // sessions fermées encore affichées
	list := openSessions("opencode", procs, procsErr, o.records, o.keep, func(r record, closed bool) Session {
		cache, key := o.read, r.id
		if closed {
			cache, key = o.closed, r.id+" "+r.modified.String()
		}
		s, ok := cache[key]
		if !ok {
			var e error
			if s, e = o.session(r); e != nil {
				err = e
				return s
			}
			cache[key] = s
		}
		if closed {
			shown[key] = s
		}
		return s
	})
	o.closed = shown
	return list, err
}

// refresh relit la liste des sessions, seulement si la base a changé.
func (o *opencodeSource) refresh() error {
	stamp := ""
	for _, f := range []string{o.db, o.db + "-wal"} {
		if info, err := os.Stat(f); err == nil {
			stamp += fmt.Sprint(info.ModTime().UnixNano(), info.Size(), " ")
		}
	}
	if stamp == o.stamp {
		return nil
	}
	var rows []struct {
		ID, Directory, Title string
		Created, Updated     int64
	}
	// Les sessions filles sont celles des sous-agents.
	err := o.query(`select id, directory, title, time_created created, time_updated updated
		from session where parent_id is null and time_archived is null`, &rows)
	if err != nil {
		return err
	}
	o.stamp, o.records, o.read = stamp, nil, map[string]Session{}
	for _, r := range rows {
		o.records = append(o.records, record{id: r.ID, name: r.Title, cwd: r.Directory,
			started: time.UnixMilli(r.Created), modified: time.UnixMilli(r.Updated)})
	}
	return nil
}

func (o *opencodeSource) query(sql string, rows any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sqlite3", "-batch", "-init", os.DevNull, "-readonly", "-json",
		"-cmd", ".timeout 2000", o.db, sql)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("base opencode illisible : %s", clean(stderr.String()+" "+err.Error()))
	}
	if len(bytes.TrimSpace(out)) == 0 { // aucun résultat
		return nil
	}
	if err := json.Unmarshal(out, rows); err != nil {
		return errors.New("réponse illisible de sqlite3 pour opencode")
	}
	return nil
}

// Les messages sont parcourus du plus récent au plus ancien : grâce aux index,
// SQLite s'arrête dès qu'il a trouvé. %[1]s est l'identifiant de la session.
const opencodeDetail = `
with prompt as (
  select m.id, m.time_created at from message m
  where m.session_id = '%[1]s' and json_extract(m.data, '$.role') = 'user' and exists (
    select 1 from part p where p.message_id = m.id and json_extract(p.data, '$.type') = 'text'
      and not coalesce(json_extract(p.data, '$.synthetic'), 0))
  order by m.time_created desc, m.id desc limit 1),
last as (
  select data, time_updated from message where session_id = '%[1]s' order by time_created desc, id desc limit 1)
select
  (select json_extract(data, '$.role') from last) role,
  (select json_extract(data, '$.finish') from last) finish,
  (select json_extract(data, '$.error.name') from last) error,
  (select json_extract(data, '$.time.completed') from last) completed,
  (select time_updated from last) updated,
  (select group_concat(text, ' ') from (
    select json_extract(p.data, '$.text') text from part p
    where p.message_id = (select id from prompt) and json_extract(p.data, '$.type') = 'text'
      and not coalesce(json_extract(p.data, '$.synthetic'), 0) order by p.id)) prompt,
  (select json_extract(p.data, '$.text') from message m join part p on p.message_id = m.id
    where m.session_id = '%[1]s' and m.time_created >= coalesce((select at from prompt), 0)
      and json_extract(m.data, '$.role') = 'assistant' and json_extract(p.data, '$.type') = 'text'
    order by m.time_created desc, p.id desc limit 1) reply,
  (select json_object('model', json_extract(data, '$.modelID'), 'agent', json_extract(data, '$.agent'),
      'tokens', json_extract(data, '$.tokens.total')) from message
    where session_id = '%[1]s' and json_extract(data, '$.tokens.total') > 0
    order by time_created desc, id desc limit 1) usage,
  (select json_group_array(json(tool)) from (
    select json_object('name', json_extract(p.data, '$.tool'), 'status', json_extract(p.data, '$.state.status'),
      'current', m.time_created >= coalesce((select at from prompt), 0), 'input', json_object(
        'filePath', json_extract(p.data, '$.state.input.filePath'),
        'description', json_extract(p.data, '$.state.input.description'),
        'command', json_extract(p.data, '$.state.input.command'),
        'pattern', json_extract(p.data, '$.state.input.pattern'),
        'query', json_extract(p.data, '$.state.input.query'),
        'url', json_extract(p.data, '$.state.input.url'))) tool
    from message m join part p on p.message_id = m.id
    where m.session_id = '%[1]s' and json_extract(p.data, '$.type') = 'tool'
      and json_extract(p.data, '$.tool') not in ('todowrite', 'todoread')
    order by m.time_created desc, p.id desc limit %[2]d)) tools,
  (select json_group_array(json_object('name', content, 'status', status)) from (
    select content, status from todo where session_id = '%[1]s' order by position)) todos`

var opencodeID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type opencodeRow struct {
	Role, Finish, Error string
	Completed, Updated  int64
	Prompt, Reply       string
	Usage, Tools, Todos string // JSON
}

func (o *opencodeSource) session(r record) (Session, error) {
	s := Session{SessionID: r.id, Name: r.name, Agent: "opencode", Cwd: r.cwd, Estimated: true, StartedAt: r.started.UnixMilli()}
	if !opencodeID.MatchString(r.id) { // l'identifiant est inséré dans la requête
		return s, errors.New("identifiant de session opencode inattendu")
	}
	var rows []opencodeRow
	if err := o.query(fmt.Sprintf(opencodeDetail, r.id, maxTools), &rows); err != nil {
		return s, err
	}
	if len(rows) == 1 {
		rows[0].fill(&s)
	}
	return s, nil
}

func (r opencodeRow) fill(s *Session) {
	a := &s.Activity
	a.Prompt, a.Reply = cut(clean(r.Prompt), maxText), cut(clean(r.Reply), maxText)
	if r.Updated > 0 {
		a.Last = time.UnixMilli(r.Updated)
	}
	var usage struct {
		Model, Agent string
		Tokens       int
	}
	_ = json.Unmarshal([]byte(r.Usage), &usage)
	a.Model, a.Mode, a.Context = clean(usage.Model), clean(usage.Agent), usage.Tokens

	var todos []Task
	_ = json.Unmarshal([]byte(r.Todos), &todos)
	for i, t := range todos {
		if t.Status != "cancelled" {
			a.Tasks = append(a.Tasks, Task{ID: strconv.Itoa(i + 1), Name: clean(t.Name), Status: t.Status})
		}
	}

	var tools []struct {
		Name, Status string
		Current      int
		Input        map[string]any
	}
	_ = json.Unmarshal([]byte(r.Tools), &tools)
	slices.Reverse(tools)
	asking := false
	for _, t := range tools {
		a.use(toolLabel(clean(t.Name), func(k string) string { v, _ := t.Input[k].(string); return v }))
		if t.Current == 0 { // outil d'une demande précédente
			a.Tool = ""
		}
		asking = asking || t.Name == "question" && (t.Status == "running" || t.Status == "pending")
	}

	switch {
	case r.Role == "user":
		s.Status = "busy"
	case r.Role != "assistant" || strings.Contains(r.Error, "Aborted"):
		s.Status = "idle"
	case r.Error != "":
		s.State = "failed"
	case r.Completed == 0 && asking:
		s.Status = "waiting"
	case r.Completed == 0 || r.Finish == "tool-calls":
		s.Status = "busy"
	default:
		s.Status = "idle"
	}
}
