# Fichiers

L'assistante ne travaille sur vos fichiers que dans les dossiers que vous avez
autorisés dans la [configuration](configuration.md#dossiers-autorises).
Certains fichiers et dossiers restent protégés, même dans un dossier autorisé.

## Fichiers et dossiers protégés

Ceux-ci ne sont **jamais ouverts**, ni lus ni modifiés :

- les dossiers propres à Kleia (réglages, journal, conversations) ;
- votre dossier SSH (`~/.ssh`), qui contient vos clés privées ;
- vos identifiants git (`~/.git-credentials`, et le fichier `credentials` du
  dossier de configuration de git, `~/.config/git`).
- la configuration de rclone, qui contient les jetons de vos remotes cloud
  (`~/.config/rclone`, `~/.rclone.conf`, `%APPDATA%\rclone` sous Windows,
  et le `rclone.conf` placé à côté du programme rclone, quand Kleia trouve
  rclone au démarrage).

Ceux-ci sont lus, mais **jamais modifiés** :

- tout dossier `.git` (et le fichier `.git` d'un worktree), où qu'il soit ;
- votre configuration git (`~/.gitconfig`, `~/.config/git`) ;
- vos fichiers de démarrage du shell (`~/.zshrc`, `~/.zshenv`,
  `~/.zprofile`, `~/.zlogin`, `~/.zlogout`, `~/.bashrc`, `~/.bash_profile`,
  `~/.bash_login`, `~/.bash_logout`, `~/.profile`) et vos profils fish et
  PowerShell (`~/.config/fish`, `~/.config/powershell`,
  `Documents/PowerShell`, `Documents/WindowsPowerShell`).

Quand `XDG_CONFIG_HOME` est défini, ses dossiers `git`, `fish` et
`powershell` sont protégés de la même façon, et son dossier `rclone` et son
fichier `credentials` de git ne sont jamais ouverts.

Pourquoi : un programme que vous lancez plus tard lit ces fichiers et exécute
les commandes qu'ils contiennent, sans vous demander. Un hook git s'exécute à
votre prochain commit, un fichier de démarrage du shell à votre prochain
terminal. Une modification à cet endroit échapperait à toute validation. Une
clé privée ou un jeton, une fois lu, arriverait au modèle.

Une demande refusée indique à l'assistante que le chemin est protégé ; rien
n'est modifié. Pour changer l'un de ces fichiers, modifiez-le vous-même.
Déplacer ou renommer un dossier qui contient simplement un dépôt git reste
possible, mais pas un dossier qui contient les dossiers de Kleia ou votre
configuration (votre dossier personnel, `~/.config`, `~/Documents`).

## Résultats de recherche

Quand l'assistante cherche dans vos fichiers, le bloc d'outil affiche les
fichiers trouvés directement dans la conversation : le nom du fichier, son
dossier, sa taille et la date de sa dernière modification. Pour une recherche
par contenu, chaque résultat indique aussi le numéro de ligne et la ligne
correspondante.

La recherche est plus rapide quand [ripgrep](https://github.com/BurntSushi/ripgrep)
est installé sur votre ordinateur : Kleia l'utilise automatiquement, avec les
mêmes résultats et les mêmes règles de dossiers.

Cliquez sur un résultat pour ouvrir son aperçu dans le panneau latéral.
L'aperçu est lu sur votre ordinateur uniquement : rien n'est envoyé au modèle,
et les mêmes règles de dossiers s'appliquent (un fichier situé hors des
dossiers autorisés, dans un
[dossier protégé](#fichiers-et-dossiers-proteges), ou qui n'est pas un
fichier texte ne peut pas être prévisualisé ; le panneau en donne la raison).

## Lire des documents

En plus des fichiers texte, l'assistante lit les fichiers PDF, Word, Excel,
PowerPoint, OpenDocument et les images des dossiers autorisés, convertis en
texte par le module que **Réglages › Documents** attribue à leur type,
exactement comme pour un fichier joint (voir [Documents](documents.md)).
Quand aucun module ne lit ce type, que le fichier est trop volumineux ou
protégé par un mot de passe, ou qu'aucun texte n'y est trouvé, l'assistante
explique pourquoi elle ne peut pas le lire. L'aperçu du panneau latéral
n'affiche toujours que les fichiers texte.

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
