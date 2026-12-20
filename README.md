# agent-map-go

[English](README.en.md) · **Français**

Carte mentale de tes sessions [Claude Code](https://claude.com/claude-code), [pi](https://pi.dev) et [opencode](https://opencode.ai), dans le terminal : d'un coup d'œil, celles qui attendent une réponse, celles qui travaillent et celles qui ont fini.

```text
 1 à débloquer   1 en cours   1 au repos   1 fermée    arbre  liste

                         ╭─ ●  claude  api-auth  attend une autorisation · 2 min
                         │    « Ajoute la connexion par jeton »
          ╭─  boutique ──┤    → Bash go test ./...
          │              │
          │              ╰─ ▶  pi  refonte-panier  travaille ?
 Agents ──┤                   « Simplifie le calcul du panier »
          │                   █████░░░ 3/5  → edit panier.go
          │
          │              ╭─ ✓  opencode  articles  a fini, prête pour la suite ? · 5 min
          ╰─  blog     ──┤    « Corrige les fautes du dernier article »
                         │
                         ╰─ ◌  opencode  theme  fermée · 3 j
                              « Change les couleurs du site »
```

Quand plusieurs agents sont présents, chaque session porte l'étiquette colorée du sien : `claude`, `pi` ou `opencode`. Les sessions fermées sont en gris.

Deux vues sont disponibles : l'arbre ci-dessus, et une liste d'une ligne par session, où ce qui t'attend est en haut :

```text
 1 à débloquer   1 en cours   1 au repos   1 fermée    arbre  liste

 À DÉBLOQUER
 ●  boutique   claude     api-auth        attend une autorisation                  2 min

 EN COURS
 ▶? boutique   pi         refonte-panier  █████░░░ 3/5 → edit panier.go

 AU REPOS
 ✓? blog       opencode   articles        « Corrige les fautes du dernier… »       5 min

 FERMÉES
 ◌  blog       opencode   theme           « Change les couleurs du site »            3 j
```

Dans l'arbre, les sessions sont regroupées par dépôt git, et les worktrees créés par Claude sont rattachés à leur projet. La carte ne modifie jamais une session d'elle-même : seules les touches `o`, `n` et `x` agissent sur les agents.

## Installation

Prérequis : au moins un des trois agents, et Go 1.22 ou plus si tu n'utilises pas une release. Pour Claude Code, la commande `claude` doit être dans le `PATH`, dans une version qui prend en charge `claude agents --json` (sinon : `claude update`). Pour opencode, il faut la commande `sqlite3` (3.33 ou plus).

Sous Arch Linux et Manjaro, avec le paquet de la [dernière release](https://github.com/Padiwa/agent-map-go/releases/latest) :

```sh
gh release download -R Padiwa/agent-map-go -p '*_linux_amd64.pkg.tar.zst'
sudo pacman -U agent-map-go_*_linux_amd64.pkg.tar.zst
```

Les releases contiennent aussi des archives pour Linux, macOS et Windows. Avec Go :

```sh
go install github.com/Padiwa/agent-map-go@latest
```

Ou depuis les sources :

```sh
git clone https://github.com/Padiwa/agent-map-go.git
cd agent-map-go
go build
```

## Utilisation

```sh
agent-map-go
```

| Option | Effet |
|---|---|
| `--once` | affiche la carte une fois puis quitte (automatique si la sortie n'est pas un terminal) |
| `--version` | affiche la version puis quitte |
| `--all` | inclut les sessions d'arrière-plan terminées de Claude Code |
| `--recent 7d` | ajoute les sessions fermées depuis moins de 7 jours (`30m`, `12h`, `30d`…) |

L'aide intégrée (`agent-map-go --help`) est en anglais.

| Touche | Action |
|---|---|
| `↑` / `↓` (ou `Maj+Tab` / `Tab`) | passer d'une session à l'autre ; dans une fiche, défiler |
| `→` ou `Entrée`, ou clic sur une session | ouvrir la fiche |
| `←` ou `Échap` | revenir à la carte |
| molette | défiler |
| `o` | ouvrir la session choisie dans le terminal |
| `n` | lancer un nouvel agent Claude Code en arrière-plan |
| `x` | arrêter la session d'arrière-plan choisie, après confirmation |
| `v`, ou clic sur « arbre » ou « liste » en haut | changer de vue |
| `s` | changer le tri : état (par défaut), nom de projet, dernière activité ; la liste n'est groupée par état qu'avec le premier |
| `q` ou `Ctrl+C` | quitter |

La fiche d'une session montre son dossier, sa branche, son modèle, la taille de son contexte, la dernière demande, la dernière réponse, ses tâches et ses derniers outils. Elle affiche donc des extraits de conversation : attention aux partages d'écran.

Pour sélectionner du texte, maintiens `Maj` pendant la sélection (selon le terminal), car la souris est captée par le programme.

### Piloter les agents

| Session | `o` ouvrir | `x` arrêter |
|---|---|---|
| Claude Code en arrière-plan (`claude --bg`) | oui | oui |
| Claude Code dans un autre terminal | non | non |
| Claude Code, pi ou opencode, fermée (affichée avec `--recent`) | oui | non |
| pi ou opencode, ouverte | non | non |

`o` laisse le terminal à l'agent ; la carte revient quand tu le quittes (`Ctrl+Z` pour une session Claude Code en arrière-plan, qui continue de tourner).

Une session fermée quitte la carte, mais sa conversation est conservée : relance avec `--recent 7d` pour la retrouver et la rouvrir avec `o`.

`n` demande un dossier, puis une consigne. Claude Code doit déjà faire confiance à ce dossier : sinon, lances-y `claude` une fois. L'agent utilise tes réglages et ton quota habituels.

## Fonctionnement

### Claude Code

La liste des sessions vient de `claude agents --json`. Le dernier prompt, l'outil en cours et l'avancement des tâches sont lus dans les historiques `.jsonl` de `~/.claude/projects` (ou de `$CLAUDE_CONFIG_DIR/projects`).

Avec `--recent`, les sessions fermées sont retrouvées dans ces mêmes historiques. Le premier affichage peut prendre quelques secondes s'ils sont gros.

Le format de ces historiques n'est pas documenté : s'il change, ces détails peuvent disparaître, mais la carte reste affichée.

### pi

pi n'annonce pas ses sessions ouvertes. Sous Linux, elles sont retrouvées à partir des processus `pi` et de leur dossier ; ailleurs, la carte montre les sessions modifiées depuis moins de 30 minutes. Les détails viennent de `~/.pi/agent/sessions` (ou de `$PI_CODING_AGENT_SESSION_DIR`, ou de `$PI_CODING_AGENT_DIR/sessions`).

L'état est déduit du dernier message enregistré, d'où le « ? » qui le suit (dans la liste, il suit l'icône). Une demande d'autorisation venant d'une extension n'est pas visible : la session apparaît alors comme « travaille ? ».

### opencode

Comme pour pi, les sessions ouvertes sont déduites des processus et l'état est suivi d'un « ? ». Les détails viennent de la base `~/.local/share/opencode/opencode.db` (ou `$XDG_DATA_HOME/opencode/opencode.db`), lue avec `sqlite3` en lecture seule et seulement quand elle change. Sans `sqlite3`, les sessions apparaissent sans détails.

Les demandes d'autorisation ne sont pas reconnues, et les sessions lancées depuis `opencode serve` ou `opencode web` ne sont pas affichées.

## Utiliser comme bibliothèque

La lecture des sessions est un paquet Go, `sessions`, qu'un autre programme peut importer :

```go
import "github.com/Padiwa/agent-map-go/sessions"

src := sessions.NewSources(0) // 7*24*time.Hour pour ajouter les sessions fermées depuis moins de 7 jours
snap := src.Load(false)       // true : comme --all
if snap.Err != nil {
	log.Print(snap.Err) // snap.Sessions peut quand même être remplie
}
for _, s := range snap.Sessions {
	done, total := s.Activity.Progress()
	fmt.Println(s.Agent, s.Title(), s.Status, s.Activity.Tool, done, total)
}
```

Garde la même `Sources` d'un chargement à l'autre : elle ne relit que ce qui est nouveau. `Session.Estimated` vaut `true` quand l'état est déduit (le « ? » de la carte, pour pi et opencode). Le reste est décrit par `go doc github.com/Padiwa/agent-map-go/sessions`.

Le paquet est sous AGPL comme le reste du dépôt : un programme qui l'importe doit respecter cette licence.

## Licence

Copyright (C) 2026 cmsassot. Logiciel libre sous licence [GNU AGPL](LICENSE), version 3 ou ultérieure (`AGPL-3.0-or-later`), fourni sans aucune garantie.
