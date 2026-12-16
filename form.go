package main

import "unicode/utf8"

// form est la saisie d'un nouvel agent : son dossier, puis sa consigne.
type form struct {
	fields [2]string
	at     int
	err    error
}

// handle traite une touche ; closed indique que la saisie est finie, et cmd ce
// qu'il faut lancer (rien si elle est annulée).
func (f *form) handle(e event) (cmd *command, closed bool) {
	field := &f.fields[f.at]
	switch e.action {
	case typed:
		*field += string(e.char)
	case erase:
		_, n := utf8.DecodeLastRuneInString(*field)
		*field = (*field)[:len(*field)-n]
	case eraseAll:
		*field = ""
	case next, previous, up, down:
		f.at = 1 - f.at
	case back:
		return nil, true
	case enter:
		if f.at == 0 {
			if _, f.err = folder(f.fields[0]); f.err == nil {
				f.at = 1
			}
			return nil, false
		}
		c, err := startCommand(f.fields[0], f.fields[1])
		if f.err = err; err == nil {
			return &c, true
		}
		return nil, false
	default:
		return nil, false
	}
	f.err = nil
	return nil, false
}

func (f *form) lines(cols int) []string {
	lines := []string{fit(cols, sg(" Nouvel agent Claude Code en arrière-plan", bold)), ""}
	for i, label := range []string{" Dossier   ", " Consigne  "} {
		text, color := f.fields[i], gray
		if i == f.at {
			text, color = text+"▏", cyan
		}
		rows := wrap(text, cols-width(label))
		if len(rows) == 0 {
			rows = []string{""}
		}
		for j, row := range rows {
			if j > 0 {
				label = "           "
			}
			lines = append(lines, fit(cols, sg(label, color), sg(row)))
		}
		lines = append(lines, "")
	}
	if f.err != nil {
		lines = append(lines, fit(cols, sg(" ⚠ "+f.err.Error(), red)))
	}
	return lines
}
