# Installer le tableau — issues GitHub

Le tableau **est le dépôt**. Rien à provisionner ailleurs, rien à connecter :
`gh` authentifié + les issues activées, c'est tout.

## 1. Prérequis

```bash
gh auth status          # doit lister le compte, avec le scope 'repo'
gh repo view --json hasIssuesEnabled -q .hasIssuesEnabled   # doit dire true
jq --version
```

Le scope `repo` couvre la lecture **et** l'écriture des issues, y compris sur
un dépôt privé. Pas besoin de `project` tant qu'on n'utilise pas les GitHub
Projects (on ne les utilise pas : le tableau se calcule, il ne se range pas).

## 2. Configurer

```bash
cp .claude/skills/pickup-task/config.example.json .claude/board.json
```

À remplir : `repo` (`owner/name`), `assignee.login` (le login GitHub — c'est
lui que compare le verrou du claim), et `backlogPath` si le markdown authored
n'est pas `docs/plan/backlog.md`.

`labels.*` : ne les change qu'avant le premier `sync`. Après, les labels
existent sur le dépôt et les renommer casserait la lecture du tableau.

## 3. Créer les issues depuis le markdown

```bash
.claude/skills/pickup-task/scripts/sync-issues.sh --dry-run   # d'abord
.claude/skills/pickup-task/scripts/sync-issues.sh             # puis
```

Ce que ça fait, dans l'ordre : crée les labels manquants (`backlog`,
`status:*`, `epic:*`, `size:*`, `priority:*`, `attente-humain`) ; crée une
issue par tâche du markdown, titrée `<id> · <titre>`, avec le marqueur
`<!-- backlog: id=… epic=… size=… deps=… -->` en tête de corps ; ferme celles
marquées `✅ FAIT` ; puis repasse pour remplacer « Bloqué par : T0-1 » par
« Bloqué par : #12 (T0-1) ».

**Idempotent** : relancer ne recrée rien et ne réécrit pas les corps. C'est ce
qu'on lance après avoir ajouté une tâche au markdown. Pour propager une
description *modifiée* dans le markdown : `--update-bodies` (il écrase le
corps de l'issue — les commentaires, eux, ne bougent jamais).

Options utiles : `--only <id>` (une seule tâche), `--throttle <s>` (défaut 1 s
entre écritures ; ne descends pas sous 1 s pour rester loin des 80
créations/minute), `--no-relink`.

## 4. Vérifier

```bash
.claude/skills/pickup-task/scripts/board.sh doctor
.claude/skills/pickup-task/scripts/board.sh queue
.claude/skills/pickup-task/scripts/preflight.sh
```

`doctor` compare les ids du markdown et ceux des issues, cherche les doublons,
les dépendances vers une tâche sans issue, les issues ouvertes sans label de
statut et les tâches en double `inProgress`.

## 5. Isolation : un worktree par tâche

Bloc `worktree` de `.claude/board.json` :

```json
"worktree": {
  "enabled": true,
  "dir": ".claude/worktrees",
  "copy": [".env", ".env.local"],
  "postCreate": ["pnpm install --frozen-lockfile"],
  "removeAfterPr": true
}
```

- `dir` est relatif au checkout **principal** — quel que soit le checkout d'où
  l'on appelle le script, les worktrees s'y retrouvent tous, jamais imbriqués
  les uns dans les autres. Il doit être gitignoré (il l'est) et ignoré par le
  lint (`eslint.config.mjs` ignore déjà `.claude/**`).
- `copy` ne doit lister que des fichiers **ignorés par git** : un worktree neuf
  n'a pas de `.env`, mais y copier un fichier suivi le rendrait sale dès la
  naissance. Le script refuse de copier un fichier suivi et le dit.
- `postCreate` tourne dans le worktree, à la création seulement. Un `pnpm
  install` y prend quelques dizaines de secondes (le store pnpm est global,
  ce sont des liens durs).

```bash
.claude/skills/pickup-task/scripts/worktree.sh list      # qui occupe quoi, ici et maintenant
.claude/skills/pickup-task/scripts/worktree.sh doctor    # worktrees oubliés, sales, ou dont la PR est mergée
.claude/skills/pickup-task/scripts/worktree.sh remove <id>
```

`remove` refuse tant qu'il reste des modifications non commitées ou des commits
non poussés — c'est délibéré : un worktree de tâche est le seul endroit où ce
travail existe.

`enabled: false` restaure le comportement d'avant (tout dans le checkout
courant). À ne faire que si `git worktree` n'est pas envisageable.

## Ce que GitHub tolère

| Pot | Limite | Ce qu'en consomme un pickup |
|---|---|---|
| lectures (`core`) | 5 000 / heure | ~15 |
| créations (issues **et** commentaires) | 500 / heure, 80 / minute | ~8 |
| recherche (`gh search`) | 30 / minute | 0 — on filtre avec `gh issue list` |

La migration initiale de 69 tâches a coûté ~200 écritures : le seul moment où
le pot des créations se voit. Un `--drain` de 3 tâches en coûte ~25.
`preflight.sh` affiche le reste du quota et refuse le pickup en dessous de 200
lectures restantes.

## Ce qui n'existe plus

- **Pas de fichier d'état.** `docs/plan/backlog.state.json` était le tableau de
  l'ancien skill `pickup-task-local` ; il n'est plus lu par personne. Le
  gitignore le garde ignoré, sans plus.
- **Pas d'intégration tierce à vérifier.** `Closes #N` est du GitHub natif —
  mais il ne ferme l'issue que sur un merge dans la branche par défaut, donc la
  réconciliation reste le filet (SKILL §2).
- **Pas de quota journalier.** C'était le problème du connecteur MCP ClickUp :
  quota quotidien, lectures comprises, `retryAfter` ≈ 23 h. GitHub compte par
  heure et sépare lecture et écriture.
