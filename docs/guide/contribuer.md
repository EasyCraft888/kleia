# Contribuer

## Tickets et commits

Le travail est découpé en tickets : un ticket
`E<épic>-<ticket>` est une tranche livrable et testable. Les messages de
commit suivent [Conventional Commits](https://www.conventionalcommits.org),
en français, avec le ticket comme portée :

```text
feat(E4-2): adaptateur compatible OpenAI
test(E3-1): faux LLM scénarisé
docs(E1-7): premiers ADR
```

## Avant d'ouvrir une pull request

```sh
task check
```

La CI (`.github/workflows/ci.yml`) lance lint, tests et build sur Linux,
macOS et Windows, puis construit ce site. Le statut `ci-ok` agrège le tout et
peut être rendu obligatoire sur `main` avec
`.github/setup-branch-protection.sh <propriétaire/dépôt>`.

## Documenter une décision

Une décision d'architecture s'écrit dans un ADR : copier une fiche de
`docs/adr/` avec le numéro suivant, puis l'ajouter à
[l'index](../adr/README.md) et à la barre latérale dans
`docs/.vitepress/config.mts`. Une décision acceptée n'est pas réécrite : une
nouvelle fiche la déclare « remplacée ».

## Écrire dans ce site

- Les pages sont du Markdown ; les liens entre pages restent relatifs et
  pointent vers le fichier `.md`, pour fonctionner aussi sur GitHub.
- Les diagrammes s'écrivent en [Mermaid](https://mermaid.js.org) dans un bloc
  de code `mermaid`.
- VitePress compile chaque page comme un template Vue : les doubles
  accolades sont interprétées partout, même entre accents graves ; seuls les
  blocs de code délimités par trois accents graves y échappent. Pour en
  écrire ailleurs, entourer le passage d'un `<span v-pre>`.

## Écrire l'aide utilisateur

Le guide utilisateur (`docs/utilisateur/`) est publié sur ce site **et**
embarqué dans l'application, qui l'affiche avec ses propres composants (voir
l'[ADR 0006](../adr/0006-documentation-utilisateur-embarquee.md)). D'où des
règles plus strictes que pour le reste du site :

- une page commence par son titre `#`, sans front matter ni composant Vue ;
- une nouvelle page s'ajoute à `docs/utilisateur/sommaire.json`, qui fixe
  l'ordre dans l'application comme dans la barre latérale ;
- les liens pointent vers `page.md` ou `page.md#section` ; les tests du
  frontend vérifient que la page et la section existent ;
- tout ticket qui change l'interface met à jour la page d'aide concernée.

Pour ouvrir l'aide sur une section depuis une feature, `app/` monte
`HelpPanel` avec `initialTarget={parseHelpTarget('validation#refuser')}`.
