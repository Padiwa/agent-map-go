package sessions

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const opencodeSchema = `
create table session (id text primary key, parent_id text, directory text, title text, time_created integer, time_updated integer, time_archived integer);
create table message (id text primary key, session_id text, time_created integer, time_updated integer, data text);
create table part (id text primary key, message_id text, session_id text, data text);
create table todo (session_id text, content text, status text, position integer);`

// opencodeDB crée une base minimale ; les requêtes SQL la remplissent.
func opencodeDB(t *testing.T, sql ...string) *opencodeSource {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 n'est pas installé")
	}
	o := newOpencodeSource()
	o.db = filepath.Join(t.TempDir(), "opencode.db")
	runSQL(t, o, append([]string{opencodeSchema}, sql...)...)
	return o
}

func runSQL(t *testing.T, o *opencodeSource, sql ...string) {
	t.Helper()
	if out, err := exec.Command("sqlite3", "-batch", o.db, strings.Join(sql, ";\n")).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 : %v\n%s", err, out)
	}
}

func ocSession(id, parent, dir string, updated time.Time) string {
	return fmt.Sprintf(`insert into session values ('%s', %s, '%s', 'Titre %s', 1000, %d, null)`, id, parent, dir, id, updated.UnixMilli())
}

// ocMessage ajoute un message au temps at, avec ses parties.
func ocMessage(at int, data string, parts ...string) string {
	sql := fmt.Sprintf(`insert into message values ('m%d', 's1', %d, %d, '%s')`, at, at, at, data)
	for i, p := range parts {
		sql += fmt.Sprintf(`; insert into part values ('p%d-%d', 'm%d', 's1', '%s')`, at, i, at, p)
	}
	return sql
}

const (
	ocUser = `{"role":"user"}`
	ocStep = `{"role":"assistant","finish":"tool-calls","modelID":"m1","agent":"build","time":{"completed":5},"tokens":{"total":900}}`
	ocOpen = `{"role":"assistant","modelID":"m1","time":{"created":5},"tokens":{"input":0}}`
	ocStop = `{"role":"assistant","finish":"stop","time":{"completed":5}}`
)

func ocText(s string) string { return `{"type":"text","text":"` + s + `"}` }

func TestOpencodeStatus(t *testing.T) {
	ask := func(status string) string {
		return `{"type":"tool","tool":"question","state":{"status":"` + status + `","input":{}}}`
	}
	failed := func(name string) string {
		return `{"role":"assistant","time":{"completed":5},"error":{"name":"` + name + `"}}`
	}
	tests := []struct{ name, message, part, status, state string }{
		{"demande envoyée", ocUser, ocText("a"), "busy", ""},
		{"entre deux étapes", ocStep, ocText("a"), "busy", ""},
		{"réponse en cours", ocOpen, ocText("a"), "busy", ""},
		{"question posée", ocOpen, ask("running"), "waiting", ""},
		{"question répondue", ocOpen, ask("completed"), "busy", ""},
		{"réponse finie", ocStop, ocText("a"), "idle", ""},
		{"interrompue", failed("MessageAbortedError"), ocText("a"), "idle", ""},
		{"erreur", failed("APIError"), ocText("a"), "", "failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := opencodeDB(t, ocMessage(1, ocUser, ocText("début")), ocMessage(2, tt.message, tt.part))
			s, err := o.session(record{id: "s1"})
			if err != nil || s.Status != tt.status || s.State != tt.state {
				t.Errorf("état = %q/%q, erreur = %v", s.Status, s.State, err)
			}
		})
	}
}

func TestOpencodeActivity(t *testing.T) {
	tool := func(name, input string) string {
		return `{"type":"tool","tool":"` + name + `","state":{"status":"completed","input":` + input + `}}`
	}
	o := opencodeDB(t,
		ocMessage(1, ocUser, ocText("Ancienne demande")),
		ocMessage(2, ocStep, ocText("Ancienne réponse"), tool("bash", `{"command":"ls"}`)),
		ocMessage(3, ocUser, ocText("Corrige"), ocText("le bug"), `{"type":"text","synthetic":true,"text":"caché"}`),
		ocMessage(4, ocStep, ocText("Je regarde"), tool("read", `{"filePath":"/a/main.go"}`), tool("todowrite", `{}`)),
		ocMessage(5, ocUser, `{"type":"text","synthetic":true,"text":"message automatique"}`),
		`insert into todo values ('s1', 'Deux', 'pending', 1), ('s1', 'Un', 'completed', 0), ('s1', 'Non', 'cancelled', 2)`)
	s, err := o.session(record{id: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	want := Activity{Prompt: "Corrige le bug", Reply: "Je regarde", Tool: "read main.go", Tools: []string{"bash ls", "read main.go"},
		Model: "m1", Mode: "build", Context: 900, Last: time.UnixMilli(5),
		Tasks: []Task{{ID: "1", Name: "Un", Status: "completed"}, {ID: "2", Name: "Deux", Status: "pending"}}}
	if !reflect.DeepEqual(s.Activity, want) {
		t.Errorf("Activity = %+v\nattendu    %+v", s.Activity, want)
	}

	runSQL(t, o, ocMessage(6, ocUser, ocText("Nouvelle demande")))
	if s, _ = o.session(record{id: "s1"}); s.Activity.Reply != "" || s.Activity.Tool != "" || len(s.Activity.Tools) != 2 {
		t.Errorf("une nouvelle demande doit effacer la réponse et l'outil en cours : %+v", s.Activity)
	}
}

func TestOpencodeSessions(t *testing.T) {
	now := time.Now()
	o := opencodeDB(t, ocSession("s1", "null", "/a", now), ocSession("fille", "'s1'", "/a", now.Add(time.Minute)),
		ocSession("ailleurs", "null", "/b", now), ocMessage(1, ocUser, ocText("un")))
	procs := []process{
		{1, "/a", now.Add(-time.Hour), []string{"opencode"}},
		{2, "/b", now.Add(-time.Hour), []string{"opencode", "serve"}},
	}
	o.processes = func(string) ([]process, error) { return append([]process(nil), procs...), nil }
	check := func(status string) {
		t.Helper()
		list, err := o.sessions()
		if err != nil || len(list) != 1 || list[0].SessionID != "s1" || list[0].Name != "Titre s1" || list[0].PID != 1 || list[0].Status != status {
			t.Errorf("sessions = %+v, erreur = %v", list, err)
		}
	}
	check("busy")
	check("busy")
	runSQL(t, o, ocMessage(2, ocStop, ocText("fini"))) // la base change : elle est relue
	check("idle")

	t.Setenv("PATH", t.TempDir())
	o.stamp = ""
	if list, err := o.sessions(); err != nil || len(list) != 1 || list[0].Status != "unknown" {
		t.Errorf("sans sqlite3 : %+v, %v", list, err)
	}
}

func TestOpencodeClosed(t *testing.T) {
	now := time.Now()
	o := opencodeDB(t, ocSession("s1", "null", "/a", now.Add(-time.Hour)), ocSession("vieille", "null", "/a", now.Add(-48*time.Hour)),
		ocMessage(1, ocUser, ocText("un")))
	o.processes = func(string) ([]process, error) { return nil, nil }
	if list, err := o.sessions(); err != nil || len(list) != 0 {
		t.Errorf("sans --recent : %+v, %v", list, err)
	}
	o.keep = 24 * time.Hour
	for range 2 {
		list, err := o.sessions()
		if err != nil || len(list) != 1 || list[0].Status != "closed" || list[0].Activity.Prompt != "un" {
			t.Errorf("sessions = %+v, %v", list, err)
		}
	}
	runSQL(t, o, fmt.Sprintf("update session set time_updated = %d where id = 's1'", now.UnixMilli()))
	o.stamp = ""
	if _, err := o.sessions(); err != nil || len(o.closed) != 1 {
		t.Errorf("l'ancienne version de la session doit être oubliée : %d en mémoire, %v", len(o.closed), err)
	}
}

func TestOpencodeErrors(t *testing.T) {
	o := opencodeDB(t)
	if _, err := o.session(record{id: "x' or 1"}); err == nil {
		t.Error("un identifiant suspect doit être refusé")
	}
	runSQL(t, o, "drop table session")
	o.processes = func(string) ([]process, error) { return nil, errors.New("pas de /proc") }
	if _, err := o.sessions(); err == nil || !strings.Contains(err.Error(), "illisible") {
		t.Errorf("erreur = %v", err)
	}
}
