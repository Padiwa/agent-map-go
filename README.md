# agent-map

[English](README.en.md) · **Français**

Carte mentale de tes sessions [Claude Code](https://claude.com/claude-code), [pi](https://pi.dev) et [opencode](https://opencode.ai), dans le terminal : d'un coup d'œil, celles qui attendent une réponse, celles qui travaillent et celles qui ont fini.

```text
 1 à débloquer   1 en cours   1 au repos   1 fermée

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

Les sessions sont regroupées par dépôt git, et les worktrees créés par Claude sont rattachés à leur projet. L'outil est en lecture seule : il ne modifie aucune session.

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

Tant que le dépôt est privé, il faut y avoir accès avec Git et lancer d'abord `go env -w GOPRIVATE='github.com/Padiwa/*'`.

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
| `--recent 7d` | ajoute les sessions pi et opencode fermées depuis moins de 7 jours (`30m`, `12h`, `30d`…) |

L'aide intégrée (`agent-map-go --help`) est en anglais.

| Touche | Action |
|---|---|
| `↑` / `↓` (ou `Maj+Tab` / `Tab`) | passer d'une session à l'autre ; dans une fiche, défiler |
| `→` ou `Entrée`, ou clic sur une session | ouvrir la fiche |
| `←` ou `Échap` | revenir à la carte |
| molette | défiler |
| `q` ou `Ctrl+C` | quitter |

La fiche d'une session montre son dossier, sa branche, son modèle, la taille de son contexte, la dernière demande, la dernière réponse, ses tâches et ses derniers outils. Elle affiche donc des extraits de conversation : attention aux partages d'écran.

Pour sélectionner du texte, maintiens `Maj` pendant la sélection (selon le terminal), car la souris est captée par le programme.

## Fonctionnement

### Claude Code

La liste des sessions vient de `claude agents --json`. Le dernier prompt, l'outil en cours et l'avancement des tâches sont lus dans les historiques `.jsonl` de `~/.claude/projects` (ou de `$CLAUDE_CONFIG_DIR/projects`).

Le format de ces historiques n'est pas documenté : s'il change, ces détails peuvent disparaître, mais la carte reste affichée.

### pi

pi n'annonce pas ses sessions ouvertes. Sous Linux, elles sont retrouvées à partir des processus `pi` et de leur dossier ; ailleurs, la carte montre les sessions modifiées depuis moins de 30 minutes. Les détails viennent de `~/.pi/agent/sessions` (ou de `$PI_CODING_AGENT_SESSION_DIR`, ou de `$PI_CODING_AGENT_DIR/sessions`).

L'état est déduit du dernier message enregistré, d'où le « ? » qui le suit. Une demande d'autorisation venant d'une extension n'est pas visible : la session apparaît alors comme « travaille ? ».

### opencode

Comme pour pi, les sessions ouvertes sont déduites des processus et l'état est suivi d'un « ? ». Les détails viennent de la base `~/.local/share/opencode/opencode.db` (ou `$XDG_DATA_HOME/opencode/opencode.db`), lue avec `sqlite3` en lecture seule et seulement quand elle change. Sans `sqlite3`, les sessions apparaissent sans détails.

Les demandes d'autorisation ne sont pas reconnues, et les sessions lancées depuis `opencode serve` ou `opencode web` ne sont pas affichées.

## Publier une version

Un tag `v…` poussé sur GitHub lance les tests, construit les paquets et crée la release :

```sh
git switch main && git pull
git tag v0.1.0
git push origin v0.1.0
```

Pour essayer la construction sans rien publier : `goreleaser release --snapshot --clean`, puis regarder dans `dist/`.
