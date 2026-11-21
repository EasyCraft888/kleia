# Installer le tableau — issues GitHub

Le tableau **est le dépôt**. Rien à provisionner ailleurs, rien à connecter :
`gh` authentifié + les issues activées, c'est tout.

## 1. Prérequis

```bash
gh auth status          # doit lister le compte, scopes 'repo' et 'project'
gh repo view --json hasIssuesEnabled -q .hasIssuesEnabled   # doit dire true
jq --version
```

Le scope `repo` couvre la lecture **et** l'écriture des issues, y compris sur
un dépôt privé — c'est lui qui porte le tableau. Le scope `project` ne sert
qu'à la **projection** sur un GitHub Project (§3 bis) : sans lui tout
fonctionne, seule la vue kanban cesse de suivre.

```bash
gh auth refresh -s project     # si le scope manque
```

## 2. Configurer

```bash
cp .claude/skills/pickup-task/config.example.json .claude/board.json
```

À remplir : `repo` (`owner/name`) et `assignee.login` (le login GitHub — c'est
lui que compare le verrou du claim). `labels.exclude` liste les labels qui
sortent une issue du tableau (`epic`, `documentation`) : ce sont les chapeaux
humains, jamais des tâches prenables.

`product` et `commands` sont ce qui rend les skills et les agents
indépendants du dépôt — ils ne nomment aucune commande ni aucun chemin du
produit, ils lisent ces deux blocs :

```json
"product": {
  "name": "MonProduit",
  "summary": "Le produit en une phrase : pour qui, quoi, sur quelle pile.",
  "context": ["README.md", "docs/architecture.md", "docs/adr/"],
  "decisions": "docs/adr/",
  "acceptance": { "main": "features/" }
},
"commands": {
  "install": "<installation des dépendances>",
  "check": "<portail complet, comme la CI>",
  "test": "<tous les tests>",
  "acceptance": "<scénarios Gherkin, accepte un chemin>",
  "lint": "<lint>", "format": "<format>",
  "dev": "<lancer l'app>", "build": "<build>"
}
```

- `product.summary` cadre le `senior-pm` ; `product.context` liste les
  documents qui font foi (le `tech-lead` et le `pr-reviewer` les relisent
  avant de trancher) ; `product.decisions` est l'endroit où consigner une
  nouvelle décision ; `product.acceptance` dit où vivent les `.feature`.
- `commands.*` se lancent depuis la racine du worktree (`cd "$WT" && <cmd>`).
  `check` est le portail avant commit et PR : il doit valoir la CI. Une clé
  sans objet dans le dépôt s'omet ; un skill qui en a besoin le signale au lieu
  d'improviser une commande.

`labels.*` : ne les change qu'avant le premier `bootstrap`. Après, les labels
existent sur le dépôt et les renommer casserait la lecture du tableau.

## 3. Créer les labels d'état

```bash
.claude/skills/pickup-task/scripts/board.sh bootstrap --dry-run   # d'abord
.claude/skills/pickup-task/scripts/board.sh bootstrap             # puis
```

Ça crée `status:ready`, `status:inProgress`, `status:inReview`,
`status:blocked` et `attente-humain`. Une fois par dépôt, et c'est tout : le
contenu des tâches vit déjà dans les issues, **rien à recopier ailleurs**.

Les labels `epic:*` et `priority:*` se créent au fil de l'eau, à la main ou
avec `gh label create` — ils portent du sens métier (à quel epic appartient la
tâche, quelle position dans l'ordre voulu), pas de l'état.

## 3 bis. La projection sur un GitHub Project (facultatif)

Le tableau se **calcule** ; il ne se range pas. Mais un humain veut le voir en
colonnes, et GitHub ne sait pas dessiner un kanban depuis des labels : il faut
un GitHub Project. On l'alimente donc en **projection** — les labels font foi,
la carte suit, rien ne relit jamais le projet pour décider.

```bash
gh project create --owner <login|org> --title "<titre>" --format json   # une fois
# ou un projet existant : gh project list --owner <login|org>
```

Puis le bloc `project` de `.claude/board.json` :

```json
"project": {
  "enabled": true,
  "owner": "<login|org>",
  "number": <n>,
  "fields": { "status": "Status", "priority": "Rank", "epic": "Epic" },
  "columns": {
    "ready": "Ready",          "inProgress": "In progress",
    "inReview": "In review",   "blocked": "Blocked",
    "done": "Done",            "awaitingHuman": "Blocked"
  },
  "order": ["Backlog", "Ready", "In progress", "In review",
            "Done", "Blocked"],
  "terminal": []
}
```

```bash
.claude/skills/pickup-task/scripts/project.sh bootstrap --dry-run
.claude/skills/pickup-task/scripts/project.sh bootstrap
.claude/skills/pickup-task/scripts/project.sh sync        # place les cartes
```

`bootstrap` **complète** les colonnes du champ `Status` sans toucher aux
existantes — réécrire la liste d'options de zéro effacerait la colonne de
chaque carte déjà placée — et crée le champ de priorité (`fields.priority`, nombre ; un champ
`Priority` en liste déjà présent reste à l'humain) et le champ d'epic
(`fields.epic`, liste, alimentée depuis les labels `epic:*`). Si le projet a
déjà des colonnes ou un champ d'epic sous d'autres noms (`Todo`,
`In Progress`, `Épic`…), mappe-les dans `columns` et `fields` plutôt que d'en
créer des doublons.

Trois choses à savoir :

- **`terminal` appartient à l'humain.** Aucune écriture du skill n'entre dans
  une colonne terminale, et aucune n'en sort une carte. Laisse la liste vide
  sauf besoin : `done` va dans `columns.done`, ce que le skill sait constater.
- **Le projet n'ouvre pas en kanban.** Aucune API ne pilote la *disposition*
  d'une vue : une fois les cartes placées, ouvrir le projet et basculer
  **Layout → Board** une fois, à la main.
- **Une issue absente du projet y est ajoutée** au premier `place` ou `sync` :
  un ticket ouvert après coup rejoint le tableau tout seul.

`enabled: false` désactive tout : `place` et `sync` deviennent des non-op, et
plus rien n'exige le scope `project`.

**Écrire une tâche**, c'est ouvrir une issue depuis GitHub, titrée
`<ID> · <titre>` avec l'id en tête (§ *Le contrat de nommage* du SKILL). Le
corps porte le critère d'acceptation, le chemin de démo, le périmètre et le
hors périmètre ; les dépendances vont dans un marqueur
`<!-- backlog: deps=CORE-3,S1-1 -->` en fin de corps, que `board.sh dep` sait
écrire.

## 4. Vérifier

```bash
.claude/skills/pickup-task/scripts/board.sh doctor
.claude/skills/pickup-task/scripts/board.sh queue
.claude/skills/pickup-task/scripts/preflight.sh
```

`doctor` cherche les ids en double, les dépendances vers une tâche inconnue,
les cycles, les issues ouvertes sans label de statut ou avec plusieurs, les
tâches en double `inProgress` — et surtout les **issues ouvertes hors tableau** :
un titre sans préfixe `<ID> · `, sur une issue qui n'est ni un epic ni de la
doc, est presque toujours une tâche qu'on a oublié de nommer.

## 5. Isolation : un worktree par tâche

Bloc `worktree` de `.claude/board.json` :

```json
"worktree": {
  "enabled": true,
  "dir": ".claude/worktrees",
  "copy": [".env", ".env.local"],
  "postCreate": ["<installation des dépendances, cf. commands.install>"],
  "removeAfterPr": true
}
```

- `dir` est relatif au checkout **principal** — quel que soit le checkout d'où
  l'on appelle le script, les worktrees s'y retrouvent tous, jamais imbriqués
  les uns dans les autres. Il doit être **gitignoré** — `.gitignore` porte
  `.claude/worktrees/` — et exclu du lint quand il y en aura un.
- `copy` ne doit lister que des fichiers **ignorés par git** : un worktree neuf
  n'a pas de `.env`, mais y copier un fichier suivi le rendrait sale dès la
  naissance. Le script refuse de copier un fichier suivi et le dit.
- `postCreate` tourne dans le worktree, à la création seulement — en général
  `commands.install`. Son coût est payé une fois par tâche.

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

Créer un backlog complet (une trentaine d'issues avec leurs labels) coûte
~150 écritures : le seul moment où le pot des créations se voit. Un `--drain`
de 3 tâches en coûte ~25. `preflight.sh` affiche le reste du quota et refuse le
pickup en dessous de 200 lectures restantes.

## Ce qui n'existe pas

- **Pas de backlog markdown.** Le dépôt est la seule source de vérité : le
  corps de l'issue *est* le contenu authored. Aucune occasion de diverger. Le GitHub Project (§3 bis) n'y change
  rien : il est en aval, jamais en amont — une **projection** que personne ne
  relit pour décider, et qu'un `project.sh sync` recalcule intégralement.
- **Pas de fichier d'état.** L'état vit dans les labels, donc dans aucun
  checkout : c'est ce qui rend les worktrees et les restacks sûrs.
- **Pas d'intégration tierce à vérifier.** `Closes #N` est du GitHub natif —
  mais il ne ferme l'issue que sur un merge dans la branche par défaut, donc la
  réconciliation reste le filet (SKILL §2).
- **Pas de quota journalier.** GitHub compte par heure et sépare lecture et
  écriture, contrairement aux connecteurs SaaS dont le quota quotidien
  englobait les lectures.
