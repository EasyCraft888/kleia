# Skills

Un skill est un ensemble d'instructions que vous donnez à Kleia pour un type
de tâche : votre revue hebdomadaire, votre façon d'écrire des emails, le format
de vos comptes rendus de réunion. Vous l'écrivez une fois ; l'assistante le
suit chaque fois qu'une demande lui correspond.

## Comment l'assistante utilise un skill

À chaque message, l'assistante voit le nom et la description de chaque skill
activé, rien de plus. Quand votre demande correspond à une description, elle
lit les instructions de ce skill, puis exécute la tâche. La description est ce
sur quoi elle se base pour décider : dites ce que fait le skill et quand
l'utiliser.

Un skill ne fait que donner des instructions. Il ne donne jamais plus de
droits à l'assistante : vos permissions s'appliquent toujours, et les actions
que vous validez vous sont toujours demandées.

## Utiliser un skill volontairement

Vous pouvez choisir vous-même le skill au lieu d'attendre que l'assistante le
choisisse. Tapez `/` au début du message : les skills activés sont listés,
filtrés au fur et à mesure de votre saisie. Choisissez-en un avec les flèches
et **Entrée** (ou un clic) : il s'affiche sous forme de pastille au-dessus de
votre message. Écrivez le message et envoyez-le : le skill est lu avant que
l'assistante réponde, et la conversation indique quel skill a été utilisé. Un
`/mot` qui n'est pas l'un de vos skills activés est envoyé comme du texte
ordinaire.

## Voir vos skills

Ouvrez **Réglages › Skills**. Chaque skill affiche son nom, sa description et
son origine : **Créé** pour un skill écrit dans Kleia, ou **Importé depuis**
un fichier, avec la date de l'import. Un skill qui liste les outils qu'il
attend les affiche ; cette liste n'accorde aucune permission.

Tant qu'il n'y a aucun skill, la section le dit et explique ce qu'est un
skill.

## Créer et modifier un skill

Dans **Réglages › Skills**, **Créer un skill** ouvre un formulaire :

- **Nom** : lettres minuscules, chiffres et tirets, comme `weekly-review`. C'est
  aussi le nom du dossier du skill.
- **Description** : ce que fait le skill et quand l'utiliser, en une ou deux
  phrases. L'assistante décide d'après elle seule si une demande a besoin du
  skill.
- **Version (facultative)**, si vous voulez numéroter vos modifications.
- **Instructions** : ce que l'assistante doit faire, en Markdown, sur autant de
  lignes que nécessaire.
- **Fichiers de ressources** : des fichiers texte auxquels renvoient les
  instructions, comme un modèle ou une liste (`.md`, `.txt`, `.json`, `.yaml`,
  `.yml`, `.csv`, `.tsv`). L'assistante n'en lit un que lorsqu'elle en a
  besoin.

Un skill que vous créez est activé immédiatement et utilisé dès votre prochain
message. Le crayon d'un skill ouvre le même formulaire pour le modifier ; le
renommer renomme son dossier. Quand Kleia refuse un skill (un nom déjà pris,
une description manquante, des instructions trop longues), la raison s'affiche
sous le champ.

## Importer un skill

**Importer un skill** ouvre le sélecteur de fichiers de votre système :
choisissez le dossier d'un skill (celui qui contient `SKILL.md`) ou une archive
zip (`.zip`, `.skill`). Les skills écrits pour Claude au format Agent Skills
fonctionnent tels quels, tant qu'ils ne contiennent que du texte : un skill qui
embarque des scripts ou des binaires est refusé.

Avant que quoi que ce soit soit ajouté, Kleia affiche le skill : son nom, sa
version et sa description, ses instructions en entier et la liste de ses
fichiers. Lisez les instructions : ce sont elles que l'assistante suivra.
**Importer** ajoute le skill, **désactivé** ; rien n'est écrit si vous
annulez. Un skill invalide ou trop volumineux est refusé avec la raison, et
rien n'est écrit.

Un skill importé indique d'où il vient et quand. Il reste du contenu externe
même une fois activé : dans une conversation où l'assistante l'utilise,
chaque action qui modifie quelque chose vous est d'abord demandée, quoi que
dise le skill. Pour faire pleinement confiance à un skill, créez le vôtre avec
son texte.

## Activer, désactiver et supprimer

L'interrupteur d'un skill l'active ou le désactive, dès votre prochain
message : un skill désactivé n'est jamais proposé à l'assistante.
**Supprimer** supprime définitivement le skill, après une confirmation.

## Skills et taille de la conversation

La liste de vos skills activés, et chaque skill que l'assistante lit,
occupent de la place dans ce que le modèle peut contenir à la fois. Sous une
réponse, la ligne de consommation affiche leur part estimée, par exemple
`~310 tokens de skills` : un skill long rend chaque message suivant de la
conversation un peu plus cher. Un skill trop volumineux pour la place restante
n'est pas lu du tout, et l'assistante en est informée de la raison ; démarrez
une nouvelle conversation, ou raccourcissez le skill et déplacez ses détails
dans des fichiers de ressources.

## Où sont conservés les skills

Les skills sont conservés sur cet ordinateur, un dossier par skill dans le
dossier `skills` du dossier de données de Kleia, avec un fichier `SKILL.md`.
Vous pouvez les lire et les modifier à la main ; Kleia voit vos modifications
au message suivant. Un dossier de skill copié là à la main compte comme
importé et démarre désactivé.

Les instructions d'un skill que l'assistante lit sont envoyées au modèle avec
le reste de la conversation : avec un fournisseur distant, elles quittent
votre machine comme vos messages.
