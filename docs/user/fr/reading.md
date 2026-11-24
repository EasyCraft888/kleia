# Lire les réponses et les documents

Les réponses de l'assistante, vos notes, l'aide et les fichiers Markdown que
vous prévisualisez ou joignez passent tous par le même lecteur. Il met en
forme les titres, les listes, les tableaux, les citations, le code, les
formules et les diagrammes.

## Code

Un bloc de code affiche son langage et se colore selon le thème clair ou
sombre de la fenêtre. Son en-tête propose :

- **Copier le code** : copie le code seul, sans le langage ni les numéros de
  ligne ;
- **Retour à la ligne** : replie les longues lignes au lieu de faire défiler
  le bloc sur le côté.

Un long bloc affiche ses numéros de ligne. Au-delà de 30 lignes, il est
replié : cliquez sur **Afficher les lignes** pour le déplier et sur
**Replier** pour le replier. Dans un bloc `diff`, les lignes ajoutées sont en
vert et les lignes retirées en rouge.

Pendant que l'assistante écrit, son code s'affiche en texte brut. Il se
colore dès que le bloc est complet.

## Tableaux

Un tableau large défile sur le côté, et un long tableau garde sa ligne
d'en-tête visible. Survolez un tableau et cliquez sur **Copier le tableau** :
ses lignes sont copiées, séparées par des tabulations, prêtes à coller dans
un tableur.

## Formules

Les formules écrites entre deux `$$` sont composées, dans une phrase ou sur
leur propre ligne :

```md
L'aire d'un disque est $$\pi r^2$$.

$$
\int_0^1 x^2 \, dx = \frac{1}{3}
$$
```

Les formules écrites `\( … \)` et `\[ … \]`, comme le font beaucoup de
modèles, sont composées aussi. Un `$` seul n'est jamais une formule : « 5 $
ou 10 $ » reste du texte, tout comme un crochet échappé tel que
`\[facultatif\]`. Une formule illisible s'affiche telle quelle, en rouge.

## Diagrammes

Un bloc de code `mermaid` est dessiné en diagramme : organigrammes,
diagrammes de séquence, frises chronologiques, diagrammes de classes et les
autres types que Mermaid connaît.

````md
```mermaid
graph TD
  Idée --> Brouillon --> Relecture --> Terminé
```
````

Passez de **Diagramme** à **Source** pour voir le texte qui l'a produit.
**Copier la source du diagramme** copie le texte Mermaid, et **Copier en
SVG** copie le dessin pour le coller dans un document. Un diagramme qui ne
peut pas être dessiné s'affiche sous forme de source, avec un avis.

Un diagramme est toujours dessiné dans le thème clair ou sombre de Kleia :
ses propres réglages (`%%{init: …}%%`), les styles qui chargent une image et
les formes image sont ignorés.

## Encadrés

Une citation qui commence par `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`,
`[!WARNING]` ou `[!CAUTION]` devient un encadré coloré avec son titre (Note,
Astuce, Important, Attention, Prudence) :

```md
> [!TIP]
> Appuyez sur ⌘S pour enregistrer une note.
```

## Copier une réponse

Survolez une réponse terminée pour afficher ses actions en dessous :

- **Copier en Markdown** copie la réponse telle que l'assistante l'a écrite,
  avec ses marques de mise en forme ;
- **Copier en texte** copie ce que vous lisez, sans les marques.

## Documents longs

L'aperçu d'une note, un fichier Markdown et une pièce jointe Markdown
proposent :

- **Rechercher dans le document** : la loupe en haut à droite, ou ⌘F
  (Ctrl+F) après avoir cliqué dans le document. Chaque occurrence est
  surlignée. Entrée passe à la suivante,
  Maj+Entrée à la précédente, et Échap ferme la recherche ;
- **Sur cette page** : quand le document a au moins trois titres et que le
  panneau est assez large, un sommaire à côté du texte. Cliquez sur un titre
  pour y aller.

## Ce que le lecteur ne fait jamais

Le texte d'une réponse ou d'un fichier peut venir de l'extérieur, par exemple
d'une page web lue par l'assistante. Le lecteur le traite comme du texte :

- le balisage de page web (HTML) s'affiche tel quel, jamais exécuté ;
- les images d'Internet ne sont pas chargées, car leur adresse pourrait
  trahir ce que vous lisez. Le lecteur affiche `[image]` à leur place ;
- un lien s'ouvre dans votre navigateur, jamais dans Kleia. Un lien vers une
  note de bas de page ou un titre du même document y fait défiler le texte ;
- les diagrammes sont dessinés en images qui n'exécutent rien et ne chargent
  rien.

Tout ce dont le lecteur a besoin pour colorer le code, composer les formules
et dessiner les diagrammes est livré avec Kleia. Rien n'est téléchargé
pendant la lecture.
