# Notes de terrain — pickup-task (issues GitHub)

Écarts entre ce que le skill suppose et ce que le dépôt fait vraiment.
À corriger au fil des runs plutôt qu'à redécouvrir.

## Migration du 2026-08-24 (ClickUp → issues GitHub)

- **69 issues créées** depuis `docs/plan/backlog.md` (#3 → #71), 6 fermées
  d'emblée (`✅ FAIT` : D-1, D-6, D-7, D-8, D-9, D-10), 58 relinkées.
  `doctor` vert. Le markdown n'a pas été touché.
- **Coût réel** : ~200 écritures et ~150 lectures, soit 40 % du pot horaire de
  créations. Une seule fois — les runs suivants sont à ~25 écritures.
- **Le parsing des tailles a dû être corrigé** par rapport au script local :
  le markdown écrit la taille de trois façons (`Taille : L` en fin de bloc,
  `— L` en fin de ligne de titre, `— L` en fin de *dernière ligne* du bloc pour
  les FR/QP/OPS). L'ancienne version rendait `size` vide pour la troisième
  forme — et comme `IFS=$'\t'` **collapse les champs vides** en bash, tout le
  TSV décalait d'un cran (`size` prenait la valeur de `done`). Les champs
  vides sont maintenant émis comme `-`.
- **Titres tronqués** : OPS-2 et FR-7 ont un titre qui court sur deux lignes
  dans le markdown ; seule la première ligne devient le titre de l'issue. Le
  corps porte le reste. À corriger dans le markdown si ça gêne.
- **T0-1 est `ready` alors que le scaffold est commité** (`f1385f6`) : le
  markdown ne porte pas de `✅ FAIT` pour lui. Soit on l'ajoute au markdown,
  soit `board.sh status T0-1 done -m "…"` à la main.
- **`docs/plan/clickup-state.md` est mort** et diverge du markdown sur 7
  tickets (T0-1, T1-6, T3-5, FR-2, FR-4, FR-5, FR-7). Ne pas le relire : les
  dépendances qui font foi sont celles de `backlog.md`, désormais projetées
  dans le marqueur `deps=` des issues.

## Vérifié en synthétique le 2026-08-24

Sur une issue jetable (`ZZ-1`, supprimée depuis) : `claim` prend et assigne ;
`claim` sur une tâche déjà `inProgress` refuse ; `comment --kind
cadrage-attente` pose le label `attente-humain` et la file bascule en
`attente-humain` ; `comment --human` le retire et le verdict retombe à
`prenable` ; `status` transitionne et écrit au fil ; `show` / `log` rendent le
fil avec les kinds.

## À vérifier au premier cas réel

- [ ] **`Closes #N`** n'a jamais fermé une issue pour de vrai ici. Vérifier au
      premier merge, et surtout vérifier qu'il **ne ferme pas** sur une PR
      empilée (base ≠ `main`) — c'est l'hypothèse qui justifie §2.
- [ ] **Réconciliation** : `pr-state.sh --task <id>` n'a jamais rencontré de
      vraie PR. Le filtre d'id est borné par des non-alphanumériques (`T1-1` ne
      matche pas `T1-10`) — vérifié en synthétique seulement.
- [ ] **Restack** : `scripts/restack.sh` n'a jamais tourné pour de vrai.
      Premier merge d'une PR empilée → le lancer en `--dry-run` d'abord.
- [ ] **Concurrence** : deux sessions visant la même tâche ne sont pas
      empêchées, seulement détectées par le claim (qui relit frais après
      écriture). L'isolation par worktree règle la collision de **fichiers**,
      pas celle du tableau. Si ça arrive vraiment, envisager un verrou.
- [ ] **Worktrees** : `worktree.sh` a été vérifié en synthétique (création,
      reprise, refus quand la branche est prise ailleurs, refus de suppression
      si sale ou non poussé). Le `postCreate` (`pnpm install`) n'a pas encore
      tourné dans un vrai pickup — chronométrer la première fois.
- [ ] **Restack dans un autre checkout** : le nouveau chemin « rebaser là où la
      branche est déjà sortie » n'a jamais servi. À observer au premier restack
      pendant qu'un autre agent tient la branche enfant.
- [ ] **Cache** : TTL 45 s, invalidé par toute écriture. Une modification faite
      *depuis GitHub* pendant ces 45 s n'est pas vue. `board.sh refresh` force.

## L'incident qui a motivé l'isolation (2026-08-24)

Deux sessions travaillaient dans le **même** checkout. Pendant qu'une session
écrivait, l'autre a fait un `git checkout origin/main` : les fichiers du skill
ont changé sous les pieds de la première, en plein milieu d'un tour. Rien n'a
été perdu (le travail était commité — `957cdc2`, repoussé depuis en `e0da45f`
sur `main`), mais l'état sur disque ne correspondait plus à ce que la session
croyait avoir. Un `git status` propre et un HEAD détaché ne se distinguent pas
d'un sabotage silencieux.

D'où `worktree.sh` (SKILL §7). Ce qu'il faut retenir des limites :

- **Ce qui n'est pas isolé** : les refs et les objets git, le tableau GitHub,
  et l'infra docker (mêmes ports, même base). Deux E2E en parallèle depuis deux
  worktrees partagent Postgres et Redis (SKILL §7 bis).
- **`.claude/worktrees/` contient des copies complètes du dépôt**, y compris
  `.claude/skills/`. Selon l'outillage, un worktree oublié peut donc présenter
  une version **périmée** d'un skill. Raison de plus pour rendre le worktree
  dès la PR poussée, et pour appeler les scripts par leur chemin dans le
  checkout principal (SKILL §7).
- `eslint.config.mjs` ignore déjà `.claude/**`, et `.gitignore` ignore
  `.claude/worktrees/` : si `dir` change, mettre les deux à jour.

## Différences assumées avec la version ClickUp

- **Le quota n'est plus le facteur de conception.** Plus de lecture paresseuse,
  plus de `maxDependencyReads` : `queue` lit tout le tableau en un appel.
- **Plus de mapping de statuts** : `ready`…`done` sont des labels, sauf `done`
  qui est l'état fermé natif de l'issue.
- **L'humain peut répondre depuis GitHub.** Le fil est une conversation :
  Grégoire commente l'issue depuis son téléphone. Mais un commentaire brut ne
  retire pas le label `attente-humain` — c'est le skill qui doit l'enregistrer
  par `comment --human` (SKILL refine-task §0).
- **Les epics sont des labels, pas des tâches** : rien à filtrer, contrairement
  aux sous-tâches ClickUp.
- **Le graphe de dépendances vit dans le corps de l'issue** (`deps=` en ids),
  pas dans une relation native GitHub. Les relations natives (sub-issues) ne
  couvrent pas « bloqué par » de façon lisible par `gh` ; les ids, si.

## Écarts constatés

_(à remplir)_
