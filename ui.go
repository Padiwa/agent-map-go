package main

import "slices"

const (
	top       = 2 // lignes au-dessus du contenu : compteurs et ligne vide
	wheelStep = 3
)

// ui est l'état de l'affichage interactif : la carte, ou la fiche d'une session.
type ui struct {
	list   []Session
	err    error
	loaded bool
	frame  int

	selected     string
	opened       bool
	follow       bool // amener la sélection à l'écran au prochain affichage
	scroll       int  // dans la carte
	detailScroll int  // dans la fiche

	// Dernier affichage, pour savoir ce qui est sous la souris.
	shown drawing
	space int
}

func (u *ui) update(s snapshot) {
	if u.err = s.err; s.err != nil { // en cas d'erreur, on garde la dernière carte
		return
	}
	u.list, u.loaded = s.list, true
	if _, ok := u.current(); !ok { // la session a disparu
		u.selected, u.opened = "", false
	}
}

func (u *ui) current() (Session, bool) {
	i := slices.IndexFunc(u.list, func(s Session) bool { return s.key() == u.selected })
	if u.selected == "" || i < 0 {
		return Session{}, false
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
	scroll, step := &u.scroll, u.move // sur la carte, les flèches changent de session
	if u.opened {
		scroll = &u.detailScroll
		step = func(n int) { *scroll += n }
	}
	switch e.action {
	case quit:
		return true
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
	case open:
		if !u.opened {
			u.open(u.selected)
		}
	case click:
		row, line := e.y-1-top, e.y-1-top+u.scroll
		if !u.opened && row >= 0 && row < u.space && line < len(u.shown.owners) && e.x > u.shown.left {
			u.open(u.shown.owners[line])
		}
	}
	return false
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
	if s, ok := u.current(); ok && u.opened {
		lines = detail(s, cols-1, spin)
		scroll, help = &u.detailScroll, " ← retour · q quitter"
	} else {
		switch {
		case !u.loaded && u.err == nil:
			lines = []string{" Recherche des sessions…"}
		case u.loaded && len(u.list) == 0:
			lines = []string{none}
		case u.loaded:
			help += " · ↑↓ choisir · → ou clic ouvrir"
			if u.shown = draw(u.list, cols, false, spin, u.selected); len(u.shown.lines) > u.space {
				u.shown = draw(u.list, cols, true, spin, u.selected)
			}
			lines = u.shown.lines
		}
		u.reveal()
	}
	*scroll = max(0, min(*scroll, len(lines)-u.space))
	if len(lines) > u.space {
		if u.opened {
			help += " · ↑↓ défiler"
		} else {
			help += " · molette défiler"
		}
	}
	foot := sg(help, gray)
	if u.err != nil {
		foot = sg(" ⚠ "+u.err.Error(), red)
	}
	screen := append([]string{fit(cols-1, header(u.list)...), ""}, lines[*scroll:min(len(lines), *scroll+u.space)]...)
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
