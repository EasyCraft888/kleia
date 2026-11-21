# Notes de terrain — pickup-task (issues GitHub)

Écarts entre ce que le skill suppose et ce que le dépôt fait vraiment.
À corriger au fil des runs plutôt qu'à redécouvrir. Ce qui est propre à un
dépôt (commandes, documents qui font foi) va dans `.claude/board.json`
(`.commands`, `.product`), pas ici.

## Choix de conception (valables pour tout dépôt)

- **Pas de backlog markdown.** Le dépôt est la seule source de vérité :
  `board.sh bootstrap` ne crée que les labels d'état, et `doctor` ne compare
  rien à un fichier — il vérifie la cohérence interne du tableau.
- **Les dépendances sont écrivables** par `board.sh dep <id> [--set | --add]`.
  La règle de fond : le graphe appartient à l'humain, le skill ne l'invente
  pas ; il l'exécute sur demande explicite.
- **Les epics sont des issues**, exclues de la file par `labels.exclude`
  (`epic`, `documentation`…) : elles portent le chapeau humain et ne sont
  jamais prenables.
- **Les invariants sont ceux du dépôt** : les règles non négociables de
  `CLAUDE.md` (s'il existe) et les documents de `.product.context`. Les agents
  `senior-pm`, `tech-lead`, `coder`, `qa-analyst` et `pr-reviewer` les relisent
  au lieu de les citer de mémoire.
- **La DoD** est le critère d'acceptation et le chemin de démo écrits dans
  chaque issue, plus `.commands.check` vert et la définition de done du dépôt.

## Points de vigilance vérifiés

- **Deux sessions peuvent travailler en parallèle sur un dépôt.** Le verrou est
  le `claim`, pas le système de fichiers. Un `git status` sale dans le checkout
  principal est souvent une autre session : ne stash rien, ne commite rien qui
  ne soit pas à toi.
- **Le worktree porte sa propre copie de `.claude/skills/`**, potentiellement
  périmée. Appelle toujours les scripts par leur chemin dans le checkout
  principal, et rends le worktree dès la PR poussée (SKILL §7).
- **`.gitignore` doit ignorer `worktree.dir`** (`.claude/worktrees/` par
  défaut) : si `worktree.dir` change, mettre le gitignore à jour dans le même
  commit.
- **Un commentaire humain brut ne retire pas `attente-humain`** — c'est le
  skill qui doit l'enregistrer par `comment --human` (refine-task §0).
- **bash 3.2 est le shell par défaut de macOS.** Il casse sur une apostrophe
  dans `${VAR:?message}` et sur un heredoc à l'intérieur d'une substitution de
  commande. Deux pièges déjà rencontrés en écrivant ces scripts : ne pas les
  réintroduire.

## Écarts constatés

_(à remplir au fil des runs)_
