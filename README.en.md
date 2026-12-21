# agent-map-go

**English** · [Français](README.md)

A mind map of your [Claude Code](https://claude.com/claude-code), [pi](https://pi.dev) and [opencode](https://opencode.ai) sessions, in the terminal: see at a glance which ones are waiting for you, which ones are working and which ones are done.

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

The interface is in French, except `--help`, which is in English. The counters at the top read: to unblock, in progress, idle, closed.

When several agents are present, each session carries the colored label of its own: `claude`, `pi` or `opencode`. Closed sessions are shown in gray.

Two views are available: the tree above, and a list with one line per session, where whatever is waiting for you comes first:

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

In the tree, sessions are grouped by git repository, and worktrees created by Claude are attached to their project. The map never modifies a session by itself: only the `o`, `n` and `x` keys act on agents.

## Installation

Requirements: at least one of the three agents, and Go 1.22 or later if you don't use a release. For Claude Code, the `claude` command must be in your `PATH`, in a version that supports `claude agents --json` (if not: `claude update`). For opencode, you need the `sqlite3` command (3.33 or later).

On Arch Linux and Manjaro, with the package from the [latest release](https://github.com/Padiwa/agent-map-go/releases/latest):

```sh
gh release download -R Padiwa/agent-map-go -p '*_linux_amd64.pkg.tar.zst'
sudo pacman -U agent-map-go_*_linux_amd64.pkg.tar.zst
```

Releases also include archives for Linux, macOS and Windows. With Go:

```sh
go install github.com/Padiwa/agent-map-go@latest
```

Or from source:

```sh
git clone https://github.com/Padiwa/agent-map-go.git
cd agent-map-go
go build
```

## Usage

```sh
agent-map-go
```

| Option | Effect |
|---|---|
| `--once` | print the map once and exit (automatic when the output is not a terminal) |
| `--version` | print the version and exit |
| `--all` | include Claude Code's completed background sessions |
| `--recent 7d` | add sessions closed less than 7 days ago (`30m`, `12h`, `30d`…) |

| Key | Action |
|---|---|
| `↑` / `↓` (or `Shift+Tab` / `Tab`) | move between sessions; scroll when a session is open |
| `→` or `Enter`, or click a session | open the session's details |
| `←` or `Esc` | go back to the map |
| mouse wheel | scroll |
| `o` | open the selected session in the terminal |
| `n` | start a new Claude Code agent in the background |
| `x` | stop the selected background session, after confirmation |
| `v`, or click "arbre" (tree) or "liste" (list) at the top | switch view |
| `s` | change the sort order: status (default), project name, last activity; the list is only grouped by status with the first one |
| `q` or `Ctrl+C` | quit |

A session's details show its folder, branch, model, context size, last prompt, last reply, tasks and latest tools. This includes excerpts from your conversations, so be careful when sharing your screen.

To select text, hold `Shift` while selecting (depending on your terminal), because the program captures the mouse.

### Controlling agents

| Session | `o` open | `x` stop |
|---|---|---|
| Claude Code in the background (`claude --bg`) | yes | yes |
| Claude Code in another terminal | no | no |
| Claude Code, pi or opencode, closed (shown with `--recent`) | yes | no |
| pi or opencode, open | no | no |

`o` hands the terminal over to the agent; the map comes back when you leave it (`Ctrl+Z` for a background Claude Code session, which keeps running).

A closed session leaves the map, but its conversation is kept: run with `--recent 7d` to find it and reopen it with `o`.

`n` asks for a folder, then a prompt. Claude Code must already trust this folder: if not, run `claude` there once. The agent uses your usual settings and quota.

## How it works

### Claude Code

The list of sessions comes from `claude agents --json`. The last prompt, current tool and task progress are read from the `.jsonl` history files in `~/.claude/projects` (or `$CLAUDE_CONFIG_DIR/projects`).

With `--recent`, closed sessions are found in these same files. The first display can take a few seconds if they are large.

The format of these files is not documented: if it changes, these details may disappear, but the map will still be shown.

### pi

pi does not report its open sessions. On Linux, they are found from the `pi` processes and their folders; on other systems, the map shows sessions modified in the last 30 minutes. Details come from `~/.pi/agent/sessions` (or `$PI_CODING_AGENT_SESSION_DIR`, or `$PI_CODING_AGENT_DIR/sessions`).

The status is inferred from the last saved message, hence the "?" after it (in the list, it follows the icon). Permission prompts from extensions are not visible: the session then appears as "travaille ?" (working).

### opencode

As with pi, open sessions are inferred from processes and the status is followed by a "?". Details come from the `~/.local/share/opencode/opencode.db` database (or `$XDG_DATA_HOME/opencode/opencode.db`), read with `sqlite3` in read-only mode and only when it changes. Without `sqlite3`, sessions appear without details.

Permission prompts are not detected, and sessions started from `opencode serve` or `opencode web` are not shown.

## Using it as a library

Session reading lives in a Go package, `sessions`, that another program can import:

```go
import "github.com/Padiwa/agent-map-go/sessions"

src := sessions.NewSources(0) // 7*24*time.Hour to add sessions closed less than 7 days ago
snap := src.Load(false)       // true: same as --all
if snap.Err != nil {
	log.Print(snap.Err) // snap.Sessions may still be filled
}
for _, s := range snap.Sessions {
	done, total := s.Activity.Progress()
	fmt.Println(s.Agent, s.Title(), s.Status, s.Activity.Tool, done, total)
}
```

Keep the same `Sources` from one load to the next: it only reads what is new. `Session.Estimated` is `true` when the state is inferred (the "?" on the map, for pi and opencode). The rest is described by `go doc github.com/Padiwa/agent-map-go/sessions`; its comments, like its error messages, are in French.

The package is under the AGPL like the rest of the repository: a program that imports it must comply with that license.

## License

Copyright (C) 2026 cmsassot. Free software under the [GNU AGPL](LICENSE), version 3 or later (`AGPL-3.0-or-later`), provided without any warranty.
