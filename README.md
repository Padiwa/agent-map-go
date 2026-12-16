# claude-map

Carte mentale de tes sessions [Claude Code](https://claude.com/claude-code) et [pi](https://pi.dev), dans le terminal : d'un coup d'œil, celles qui attendent une réponse, celles qui travaillent et celles qui ont fini.

```text
 1 à débloquer   1 en cours   1 au repos

                              ╭─ ● api-auth  attend une autorisation · 2 min
                              │    « Ajoute la connexion par jeton »
               ╭─  boutique ──┤    → Bash go test ./...
               │              │
               │              ╰─ ▶ refonte-panier  travaille
 Claude Code ──┤                   « Simplifie le calcul du panier »
               │                   █████░░░ 3/5  → Edit panier.go
               │
               ╰─  blog     ──── ✓ articles  a fini, prête pour la suite · 2 min
                                   « Corrige les fautes du dernier article »
```

Les sessions sont regroupées par dépôt git, et les worktrees créés par Claude sont rattachés à leur projet. L'outil est en lecture seule : il ne modifie aucune session.

## Installation

Prérequis : Go 1.22 ou plus, et au moins un des deux agents. Pour Claude Code, la commande `claude` doit être dans le `PATH`, dans une version qui prend en charge `claude agents --json` (sinon : `claude update`).

```sh
go install github.com/Padiwa/claude-map-go@latest
```

Ou depuis les sources :

```sh
git clone https://github.com/Padiwa/claude-map-go.git
cd claude-map-go
go build
```

## Utilisation

```sh
claude-map-go
```

| Option | Effet |
|---|---|
| `--once` | affiche la carte une fois puis quitte (automatique si la sortie n'est pas un terminal) |
| `--all` | inclut les sessions d'arrière-plan terminées |

| Touche | Action |
|---|---|
| clic sur une session | ouvrir sa fiche |
| `Tab` / `Maj+Tab`, puis `Entrée` | choisir une session au clavier, puis ouvrir sa fiche |
| `Échap` | revenir à la carte |
| `↑` / `↓` ou molette | défiler |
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
