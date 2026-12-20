// Package sessions lit les sessions de Claude Code, pi et opencode ouvertes sur
// la machine (et, sur demande, celles fermées récemment) : agent, dossier,
// état, dernière demande, outil en cours, tâches. Il ne modifie aucune session
// et n'affiche rien.
//
//	src := sessions.NewSources(0) // 24*time.Hour : aussi les sessions fermées depuis moins d'un jour
//	snap := src.Load(false)
//	if snap.Err != nil {
//		log.Print(snap.Err) // snap.Sessions peut quand même être remplie
//	}
//	for _, s := range snap.Sessions {
//		done, total := s.Activity.Progress()
//		fmt.Println(s.Agent, s.Title(), s.Status, s.Estimated, s.Activity.Tool, done, total)
//	}
//
// Garde la même Sources d'un chargement à l'autre : elle ne relit que ce qui
// est nouveau. Pour pi et opencode, l'état est déduit de leurs fichiers et peut
// être faux : Session.Estimated le signale.
//
// Claude Code est lu avec la commande « claude agents --json », opencode avec
// la commande « sqlite3 » ; pi et opencode sont retrouvés par leurs processus,
// sous Linux seulement (ailleurs : les sessions modifiées récemment).
//
// Licence : ce paquet est, comme tout le dépôt, sous GNU AGPL version 3 ou
// ultérieure (AGPL-3.0-or-later). Un programme qui l'importe doit respecter
// cette licence.
package sessions
