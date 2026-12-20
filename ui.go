package main

import (
	"os"
	"slices"

	"github.com/Padiwa/agent-map-go/sessions"
)

const (
	top       = 2 // lignes au-dessus du contenu : compteurs et ligne vide
	wheelStep = 3
)

// ui est l'état de l'affichage interactif : la carte, ou la fiche d'une session.
type ui struct {
	list   []sessions.Session
	err    error
	loaded bool
	frame  int

	selected     string
	opened       bool
	follow       bool // amener la sélection à l'écran au prochain affichage
	scroll       int  // dans la carte
	detailScroll int  // dans la fiche

	order   sorting
	asList  bool      // vue en liste au lieu de l'arbre
	tabs    int       // colonne où commence le choix de la vue, 0 s'il est caché
	form    *form     // saisie d'un nouvel agent
	ask     *question // confirmation en attente
	notice  string    // résultat de la dernière action, jusqu'à la touche suivante
	failed  bool      // la notice est une erreur
	request *command  // à lancer par la boucle principale
	pasting bool

	// Dernier affichage, pour savoir ce qui est sous la souris.
	shown drawing
	space int
}

// question demande de confirmer une action sur une session.
type question struct {
	text, key string
	cmd       command
}

func (u *ui) say(text string, err error) {
	u.notice, u.failed = text, err != nil
	if err != nil {
		u.notice = err.Error()
	}
}

func (u *ui) update(s sessions.Snapshot) {
	u.list, u.err = s.Sessions, s.Err
	u.loaded = u.loaded || s.Err == nil || len(s.Sessions) > 0
	if _, ok := u.current(); !ok { // la session a disparu
		u.selected, u.opened = "", false
	}
	if u.ask != nil && u.ask.key != u.selected {
		u.ask = nil
	}
}

func (u *ui) current() (sessions.Session, bool) {
	i := slices.IndexFunc(u.list, func(s sessions.Session) bool { return s.Key() == u.selected })
	if u.selected == "" || i < 0 {
		return sessions.Session{}, false
	}
	return u.list[i], true
}

func (u *ui) open(key string) {
	if key != "" {
		u.selected, u.opened, u.detailScroll = key, true, 0
	}
}

// handle applique une action et indique s'il faut quitter.
func (u *ui) handle(e event) bool {
	switch e.action {
	case quit:
		return true
	case pasteStart, pasteEnd:
		u.pasting = e.action == pasteStart
		return false
	}
	if u.pasting { // un texte collé ne doit rien déclencher
		if u.form == nil {
			return false
		}
		if e.action != typed {
			e = event{action: typed, char: ' '}
		}
	}
	switch {
	case u.form != nil:
		u.fill(e)
		return false
	case u.ask != nil:
		u.answer(e)
		return false
	}
	u.notice = ""
	switch e.action {
	case typed:
		return u.press(e.char)
	case click:
		u.click(e.x, e.y)
	default:
		u.navigate(e.action)
	}
	return false
}

// fill transmet une touche à la saisie d'un nouvel agent.
func (u *ui) fill(e event) {
	cmd, closed := u.form.handle(e)
	if closed {
		u.form = nil
	}
	if cmd != nil {
		u.request = cmd
		u.say("lancement de l'agent…", nil)
	}
}

// answer traite la réponse à une demande de confirmation.
func (u *ui) answer(e event) {
	if e.action == enter {
		u.request = &u.ask.cmd
	}
	u.ask = nil
}

// press applique une lettre et indique s'il faut quitter.
func (u *ui) press(char rune) bool {
	switch char {
	case 'q':
		return true
	case 'o':
		u.openAgent()
	case 'x':
		u.stopAgent()
	case 'n':
		u.newAgent()
	case 'v':
		if !u.opened {
			u.view(!u.asList)
		}
	case 's':
		if !u.opened {
			u.order = (u.order + 1) % sorting(len(sortLabels))
			u.follow, u.scroll = true, 0
			u.say("tri par "+sortLabels[u.order], nil)
		}
	}
	return false
}

func (u *ui) click(x, y int) {
	if y == 1 && u.tabs > 0 && x >= u.tabs && x < u.tabs+width(treeTab+listTab) {
		u.opened = false
		u.view(x >= u.tabs+width(treeTab))
		return
	}
	row := y - 1 - top
	line := row + u.scroll
	if !u.opened && row >= 0 && row < u.space && line < len(u.shown.owners) && x > u.shown.left {
		u.open(u.shown.owners[line])
	}
}

func (u *ui) navigate(a action) {
	scroll, step := &u.scroll, u.move // sur la carte, les flèches changent de session
	if u.opened {
		scroll = &u.detailScroll
		step = func(n int) { *scroll += n }
	}
	switch a {
	case up:
		step(-1)
	case down:
		step(1)
	case wheelUp:
		*scroll -= wheelStep
	case wheelDown:
		*scroll += wheelStep
	case left:
		u.opened = false
	case back:
		if u.opened {
			u.opened = false
		} else {
			u.selected = ""
		}
	case next:
		u.move(1)
	case previous:
		u.move(-1)
	case open, enter:
		if !u.opened {
			u.open(u.selected)
		}
	}
}

// chosen donne la session choisie, ou rappelle comment en choisir une.
func (u *ui) chosen() (sessions.Session, bool) {
	s, ok := u.current()
	if !ok {
		u.say("choisis d'abord une session avec ↑↓", nil)
	}
	return s, ok
}

func (u *ui) openAgent() {
	s, ok := u.chosen()
	if !ok {
		return
	}
	c, err := openCommand(s)
	switch {
	case err != nil:
		u.say("", err)
	case maybeOpen(s, u.list):
		u.ask = &question{"« " + cut(s.Title(), 30) + " » est peut-être déjà ouverte ailleurs. L'ouvrir ?", s.Key(), c}
	default:
		u.request = &c
	}
}

func (u *ui) stopAgent() {
	s, ok := u.chosen()
	if !ok {
		return
	}
	c, err := stopCommand(s)
	if err != nil {
		u.say("", err)
		return
	}
	u.ask = &question{"Arrêter « " + cut(s.Title(), 40) + " » ?", s.Key(), c}
}

// newAgent propose le projet de la session choisie, sinon le dossier actuel.
func (u *ui) newAgent() {
	dir, _ := os.Getwd()
	if s, ok := u.current(); ok {
		dir = s.Project
	}
	u.form = &form{fields: [2]string{shortPath(dir), ""}}
}

const treeTab, listTab = " arbre ", " liste "

func (u *ui) view(asList bool) {
	u.asList, u.follow, u.scroll = asList, true, 0
}

// header ajoute aux compteurs le choix de la vue, cliquable.
func (u *ui) header() []seg {
	h := header(u.list)
	if u.tabs = 0; u.form != nil || len(u.list) == 0 {
		return h
	}
	h = append(h, sg("   "))
	u.tabs = 1
	for _, s := range h {
		u.tabs += width(s.text)
	}
	tree, list := []string{bold, inverse}, []string{gray}
	if u.asList {
		tree, list = list, tree
	}
	return append(h, sg(treeTab, tree...), sg(listTab, list...))
}

// keysHelp rappelle les actions possibles sur la session choisie.
func (u *ui) keysHelp() string {
	help := " · n nouvel agent"
	if s, ok := u.current(); ok {
		if _, err := stopCommand(s); err == nil {
			help = " · x arrêter" + help
		}
		if _, err := openCommand(s); err == nil {
			help = " · o ouvrir" + help
		}
	}
	return help
}

// move change la sélection en suivant l'ordre de la carte.
func (u *ui) move(step int) {
	var order []string
	for _, o := range u.shown.owners {
		if o != "" && !slices.Contains(order, o) {
			order = append(order, o)
		}
	}
	if u.opened || len(order) == 0 {
		return
	}
	i := slices.Index(order, u.selected)
	if i < 0 && step < 0 {
		i = 0
	}
	u.selected, u.follow = order[(i+step+len(order))%len(order)], true
}

func (u *ui) screen(cols, rows int) []string {
	u.space = max(1, rows-4)
	spin := spinner[u.frame%len(spinner)]
	scroll, help := &u.scroll, " q quitter"
	u.shown = drawing{}
	var lines []string
	if u.form != nil {
		lines = u.form.lines(cols - 1)
		scroll, help = new(int), " Entrée valider · Tab changer de champ · Ctrl+U effacer · Échap annuler"
		*scroll = len(lines) // la fin de la saisie reste visible
	} else if s, ok := u.current(); ok && u.opened {
		lines = detail(s, cols-1, spin)
		scroll, help = &u.detailScroll, " ← retour · q quitter"+u.keysHelp()
	} else {
		switch {
		case !u.loaded && u.err == nil:
			lines = []string{" Recherche des sessions…"}
		case u.loaded && len(u.list) == 0:
			lines = []string{none}
		case u.loaded:
			help += u.keysHelp() + " · v vue · s trier · ↑↓ choisir · → ou clic fiche"
			if u.asList {
				u.shown = drawList(u.list, cols-1, spin, u.selected, u.order)
			} else if u.shown = draw(u.list, cols, false, spin, u.selected, u.order); len(u.shown.lines) > u.space {
				u.shown = draw(u.list, cols, true, spin, u.selected, u.order)
			}
			lines = u.shown.lines
		}
		u.reveal()
	}
	*scroll = max(0, min(*scroll, len(lines)-u.space))
	if len(lines) > u.space && u.form == nil {
		if u.opened {
			help += " · ↑↓ défiler"
		} else {
			help += " · molette défiler"
		}
	}
	foot := sg(help, gray)
	switch {
	case u.form != nil:
	case u.ask != nil:
		foot = sg(" "+u.ask.text+" Entrée confirmer · autre touche annuler", yellow)
	case u.notice != "" && u.failed:
		foot = sg(" ⚠ "+u.notice, red)
	case u.notice != "":
		foot = sg(" "+u.notice, cyan)
	case u.err != nil:
		foot = sg(" ⚠ "+u.err.Error(), red)
	}
	screen := append([]string{fit(cols-1, u.header()...), ""}, lines[*scroll:min(len(lines), *scroll+u.space)]...)
	for len(screen) < rows-1 {
		screen = append(screen, "")
	}
	return append(screen, fit(cols-1, foot))
}

// reveal fait défiler la carte jusqu'à la session choisie au clavier.
func (u *ui) reveal() {
	first := slices.Index(u.shown.owners, u.selected)
	if !u.follow || u.selected == "" || first < 0 {
		return
	}
	u.follow = false
	last := first
	for last+1 < len(u.shown.owners) && u.shown.owners[last+1] == u.selected {
		last++
	}
	u.scroll = min(max(u.scroll, last-u.space+1), first)
}
