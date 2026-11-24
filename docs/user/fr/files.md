# Fichiers

L'assistante ne travaille sur vos fichiers que dans les dossiers que vous avez
autorisés dans la [configuration](configuration.md#dossiers-autorises). Les
dossiers propres à Kleia (réglages, journal, conversations) ne sont jamais
ouverts, même s'ils se trouvent dans un dossier autorisé.

## Résultats de recherche

Quand l'assistante cherche dans vos fichiers, le bloc d'outil affiche les
fichiers trouvés directement dans la conversation : le nom du fichier, son
dossier, sa taille et la date de sa dernière modification. Pour une recherche
par contenu, chaque résultat indique aussi le numéro de ligne et la ligne
correspondante.

Cliquez sur un résultat pour ouvrir son aperçu dans le panneau latéral.
L'aperçu est lu sur votre ordinateur uniquement : rien n'est envoyé au modèle,
et les mêmes règles de dossiers s'appliquent (un fichier situé hors des
dossiers autorisés, dans les dossiers de Kleia, ou qui n'est pas un fichier
texte ne peut pas être prévisualisé ; le panneau en donne la raison).

## Aperçu

Quand l'assistante lit un fichier, le bloc d'outil affiche son contenu en
texte brut, dans une police à chasse fixe :

- un long fichier est coupé : un avis précise que seul son début est affiché,
  avec la taille du fichier entier ;
- un fichier téléchargé depuis Internet porte le badge **Téléchargé · non
  fiable**. Son contenu est externe : le lire marque la conversation (voir
  [Contenu externe](external-content.md#fichiers-telecharges)).

Les fichiers sont affichés comme du texte : un fichier qui contient du
balisage de page web est affiché tel quel, jamais interprété. Un fichier
Markdown (`.md`) fait exception : il est mis en forme par le
[lecteur](reading.md), avec ses titres, listes, tableaux, code, formules et
diagrammes. Passez à **Source** pour voir son texte tel quel, puis revenez à
**Rendu**. Même mis en forme, son balisage de page web n'est jamais exécuté,
ses images d'Internet ne sont pas chargées et ses liens s'ouvrent dans votre
navigateur.

## Supprimer des fichiers

Supprimer des fichiers demande toujours votre validation au préalable, sauf si
vous avez modifié cette règle. La
[fenêtre de validation](validation.md#la-fenetre-de-validation) liste
**chaque** fichier que l'assistante veut supprimer ; décochez ceux que vous
voulez garder, puis approuvez. Les fichiers supprimés ne vont pas dans la
corbeille.
