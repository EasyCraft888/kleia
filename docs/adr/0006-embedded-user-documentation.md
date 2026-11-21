# 0006 – Documentation utilisateur embarquée et rendu Markdown

- Statut : acceptée
- Date : 2026-11-21

## Contexte

L'utilisateur doit trouver de l'aide dans l'application, hors ligne, à côté
de l'écran concerné (par exemple depuis la fenêtre de validation). La même
aide doit aussi être lisible sur le site de documentation (VitePress).

Par ailleurs, l'interface affiche du Markdown venant du modèle : réponses de
l'agent, résumés, contenus de notes. Ce texte n'est pas fiable (voir la
section « Sécurité : injection de prompt » des spécifications) : il peut
contenir du HTML, des liens `javascript:` ou des images distantes servant à
exfiltrer des données dans leur URL.

Options étudiées pour l'aide :

- **Embarquer un second site VitePress** et l'ouvrir dans une fenêtre :
  simple, mais d'un autre style que l'application, sans lien avec l'écran
  actif, et une seconde application à livrer.
- **Écrire l'aide en composants React** : intégrée, mais illisible hors de
  l'application et pénible à rédiger.
- **Markdown partagé, deux rendus** : les mêmes fichiers servent au site et à
  l'application, qui les affiche avec ses propres composants.

## Décision

- L'aide est écrite en Markdown dans `docs/utilisateur/`, en GFM strict :
  pas de front matter, pas de composant Vue, un titre de niveau 1 par page,
  liens relatifs vers des `.md`. `sommaire.json` donne l'ordre des pages aux
  deux rendus.
- Le frontend importe ces fichiers au build (`import.meta.glob`) : ils sont
  embarqués dans le binaire avec `frontend/dist`, sans code Go.
- La feature `help` les affiche dans l'application et expose une cible
  `page#section` pour l'aide contextuelle. Les ancres suivent la règle de
  VitePress : un même lien fonctionne dans les deux rendus.
- Un seul lecteur Markdown, `shared/ui/markdown` (react-markdown et
  remark-gfm), sert à l'aide comme aux réponses du modèle. Il est sûr par
  défaut :
  - le HTML brut n'est jamais interprété ;
  - les URL dangereuses (`javascript:`, `data:`…) sont neutralisées ;
  - aucune image distante n'est chargée : seules les images fournies par
    l'appelant (ressources embarquées) s'affichent, les autres deviennent
    un lien inerte ;
  - aucun lien ne navigue dans le WebView : chaque clic est confié à
    l'appelant, qui ouvre le navigateur du système ou une page d'aide.

## Conséquences

- Une page d'aide se relit sur le site et dans l'application ; le build
  VitePress (liens morts) et les tests du frontend (sommaire, liens entre
  pages) la vérifient tous deux.
- Chaque ticket d'interface met à jour la page d'aide concernée.
- Les réponses du modèle ne peuvent ni exécuter de script, ni charger de
  ressource distante, ni sortir l'utilisateur de l'application.
- Le rendu repasse sur tout le texte à chaque morceau reçu en flux ; à
  optimiser (découpage par blocs) si de longues réponses ralentissent.
- Plus tard, un module `help` pourra exposer la même aide à l'agent : contenu
  embarqué, donc fiable, sans contamination de la conversation.
