# Valider les actions

Chaque outil de Kleia (lire un fichier, envoyer un email, supprimer une
tâche…) a un niveau de validation. **Vous seul** le décidez ; ni le modèle ni
un outil ne peut le changer.

## Les trois niveaux

| Niveau | Ce qui se passe |
| --- | --- |
| Automatique | L'action s'exécute sans vous demander. |
| À confirmer | Kleia s'arrête et vous montre l'action avant de l'exécuter. |
| Interdit | L'outil n'est même pas proposé au modèle. |

Les modules sont livrés avec des réglages prudents. Un outil de serveur MCP
est toujours « à confirmer » tant que vous n'avez rien changé.

## Valeurs par défaut des outils intégrés

- `core.delegate` confie une tâche à un sous-agent : il s'exécute
  automatiquement, et chaque action du sous-agent suit son propre niveau
  (voir [Sous-agents](sub-agents.md)). `core.subagent_wait` (lire les
  réponses des sous-agents) et `core.subagent_stop` (en arrêter un)
  s'exécutent automatiquement eux aussi.
- `scratchpad.write` et `scratchpad.read` ne touchent que le brouillon de la
  conversation : ils s'exécutent automatiquement, même dans une conversation
  avec du contenu externe. Dans une telle conversation, ce que renvoie le
  brouillon compte comme du contenu externe.
- `help.list`, `help.read` et `help.search` ne font que lire ce guide, qui
  fait partie de l'application : ils s'exécutent automatiquement et ne
  comptent jamais comme du contenu externe.
- `email.list`, `email.search` et `email.read` ne font que lire votre courrier
  et ne marquent jamais un message comme lu : ils s'exécutent
  automatiquement, même dans une conversation contenant du contenu externe.
  Ce qu'ils renvoient est du contenu externe : la conversation est alors
  traitée comme telle.
- Une règle de votre cru l'emporte toujours : `email.read` réglé sur « À
  confirmer » demande votre accord avant chaque lecture.
- `email.send` envoie un email : il demande votre accord par défaut, et rien
  ne part avant que vous n'ayez approuvé. Chaque accord ne couvre **qu'un seul
  email** : « Pour cette session » n'est jamais proposé, et l'email suivant
  redemande. Dans une conversation contenant du contenu externe, il demande
  même si vous l'avez réglé sur « Automatique ».
- La fenêtre indique l'adresse depuis laquelle l'email part. Une réponse part
  toujours du compte sur lequel l'original a été reçu. Pour un nouvel email
  avec plusieurs comptes, l'assistante doit en nommer un ; avec un seul
  compte, il est rempli pour vous.
- Une fois envoyé, une copie de l'email est enregistrée dans votre dossier
  Envoyés, avec ses destinataires en Cci. Si cette copie échoue, l'email est
  tout de même envoyé et l'assistante vous en explique la raison (voir
  [Copie des emails envoyés](configuration.md#copie-des-emails-envoyes)).
- Un email peut porter des pièces jointes : des fichiers des dossiers que
  vous avez autorisés aux outils de fichiers de Kleia (voir
  [Fichiers](files.md)), 20 Mio au plus une fois encodés, tous fichiers
  confondus, et 10 fichiers au plus. Un fichier hors de ces dossiers, dans
  une zone protégée de l'application ou trop volumineux est refusé avant
  l'ouverture de la fenêtre. Les fichiers sont lus au moment où l'email
  part, après votre validation : un fichier modifié ou supprimé entre-temps
  arrête l'email, et rien n'est envoyé. Tout type de compte envoie des
  pièces jointes, jamais un email sans elles. Un compte Outlook envoie
  environ 1,6 Mio de fichiers au plus, et refuse un email plus lourd avant
  l'ouverture de la fenêtre (voir [Outlook](outlook.md#pieces-jointes)) ;
  Apple Mail et Outlook classique joignent une copie privée de chaque
  fichier, supprimée ensuite (voir
  [Apple Mail et Outlook classique](mail-app.md#pieces-jointes)).
- La fenêtre liste les pièces jointes sous le corps, sous **Pièces
  jointes** : chaque fichier par son nom, sa taille et son chemin complet
  sur votre disque, coché pour être envoyé. Décochez un fichier pour le
  retirer de l'email ; cochez-le de nouveau pour le remettre. Vous pouvez
  retirer tous les fichiers ; vous ne pouvez ni en ajouter ni changer un
  chemin depuis la fenêtre. L'assistante apprend quels fichiers vous avez
  retirés, comme pour toute autre modification du brouillon. Sous la liste,
  le nombre et la taille totale des fichiers conservés ; quand ils
  approchent la limite du compte (80 %), un avertissement indique cette
  limite : retirez un fichier si l'email est refusé. Un fichier venu
  d'Internet est signalé **Téléchargé** ; dans une conversation avec du
  contenu externe, un avertissement au-dessus des fichiers vous demande de
  vérifier que vous vouliez bien les envoyer (voir
  [Contenu externe](external-content.md#emails-avec-pieces-jointes)). Une fois l'email
  envoyé, l'assistante apprend les noms et tailles des fichiers envoyés, et
  le journal les liste, jamais leur contenu ni leur chemin.
- `calendar.list`, `calendar.search` et `calendar.read` ne font que lire vos
  agendas : ils s'exécutent automatiquement. Ce qu'ils renvoient est du
  contenu externe (une invitation est écrite par quelqu'un d'autre).
- `calendar.create`, `calendar.update` et `calendar.delete` modifient votre
  agenda et peuvent prévenir les participants : ils demandent votre accord à
  chaque fois, une modification par accord, comme `email.send`. Un agenda
  que vous pouvez seulement lire est refusé avant l'ouverture de la fenêtre.
- `contacts.list`, `contacts.search` et `contacts.read` ne font que lire vos
  contacts : ils s'exécutent automatiquement. Ce qu'ils renvoient est du
  contenu externe (un carnet partagé, ou une fiche que l'on vous a envoyée,
  peut contenir n'importe quoi, à commencer par ses notes).
- `contacts.create` et `contacts.update` modifient vos contacts : ils
  demandent votre accord, et « pour cette session » peut être proposé. Des
  contacts que vous pouvez seulement lire (Contacts.app, Outlook classique,
  un fichier `.vcf`) sont refusés avant l'ouverture de la fenêtre.

## Accepter ou refuser

Quand une action est « à confirmer », une fenêtre la décrit : l'outil, ses
arguments et, si un sous-agent est en jeu, toute la chaîne d'appel (par
exemple : Assistant › sous-agent « research » › notes.create).

### Refuser

Refuser n'interrompt pas la conversation : Kleia apprend que vous avez dit non
et peut proposer une autre façon de faire.

### Arrêter

Vous pouvez arrêter Kleia à tout moment, même au milieu d'une suite d'actions.

## Régler les niveaux

Les niveaux se règlent outil par outil (`files.delete`) ou par famille
(`files.*`, `email.*`). Voir [Configuration](configuration.md#regles-de-validation).

Une règle peut aussi borner ce que son outil touche (dossiers, comptes
email, destinataires) : une action hors de ces contraintes vous est demandée,
ou refusée. Voir [Contraintes](configuration.md#contraintes).

Une conversation peut être rendue plus stricte que ces niveaux, jamais plus
permissive : voir [Réglages de la conversation](conversation.md#permissions).
Ses règles peuvent restreindre vos contraintes (moins de dossiers), jamais
les élargir : une action hors de vos propres contraintes est toujours
demandée, ou refusée, quoi que dise la conversation.

## Quand l'assistante demande une permission

L'assistante ne change jamais un niveau. Quand une tâche en a besoin, elle
peut vous le demander avec l'outil `permissions.request` : elle indique
l'outil, le niveau voulu (« Exécuter sans demander » ou « Demander avant
chaque appel »), des limites éventuelles (les dossiers, les comptes email ou les
destinataires concernés) et sa raison. La fenêtre montre le tout ; la raison
est mise à part, comme les mots de l'assistante et non un conseil de Kleia.

- **Une fois** : seul le prochain appel de cet outil, dans cette
  conversation et dans les limites demandées, s'exécute au niveau demandé.
  Un appel hors de ces limites demande comme d'habitude et garde
  l'autorisation ; le suivant revient à vos niveaux.
- **Pour cette conversation** : la règle est enregistrée dans les réglages
  de la conversation, avec ses limites : un appel hors de ces limites
  demande toujours. Elle apparaît dans l'onglet Permissions de la
  conversation. Vos propres niveaux et les autres conversations ne changent
  pas.
- **Refuser** : rien ne change, et la note facultative dit pourquoi à
  l'assistante.

Une conversation ne peut jamais être plus permissive que vos propres
niveaux : quand l'assistante demande plus qu'ils ne permettent (un outil
réglé sur « Demander », à exécuter sans demander), « Pour cette
conversation » est désactivé et explique pourquoi ; vous pouvez toujours
l'accorder une fois, ou changer vos niveaux dans les réglages. Certaines
demandes reçoivent une réponse sans fenêtre : un outil que vous interdisez
reste interdit, un email à envoyer demande toujours, un par un, et un outil
qui a déjà le niveau demandé n'a besoin de rien de plus. Vous pouvez
interdire `permissions.request` lui-même, comme tout outil.

Dans une conversation contenant du contenu externe, la demande propose à la
place « Oui, cette fois » et « Oui, toujours, même dans les conversations
contaminées » (voir plus bas) : « toujours » enregistre la règle dans la
conversation, comme « Pour cette conversation », et fait confiance à l'outil
même quand la conversation est contaminée.

## La fenêtre de validation

Quand une action attend votre réponse, une fenêtre s'ouvre par-dessus
l'application :

- **l'action en clair** (« Envoyer un email à Julien Morel », « Supprimer 5
  fichiers (1,8 Go) », « Déplacer draft.md vers archive/draft.md »), puis qui
  la demande : l'assistante, ou un sous-agent à qui elle a délégué ;
- **pourquoi on vous demande** : l'outil est réglé sur « À confirmer » dans
  vos réglages, l'action sort des dossiers, comptes ou destinataires que sa
  règle permet, ou la conversation contient du contenu externe ;
- **ce qui sera fait** : un brouillon d'email que vous pouvez modifier, la
  liste des fichiers, où vous décochez ceux à conserver, ou, pour les autres
  actions, un formulaire avec le détail de l'action que vous pouvez corriger
  avant d'approuver ;
- **la portée** : « Une fois », ou « Pour cette session » pour ne plus
  demander cet outil dans cette conversation. Certaines actions (envoyer un
  email) sont toujours « Une fois ». Une conversation contenant du contenu
  externe a ses propres choix : voir plus bas.

Cliquez sur le bouton d'action précis (par exemple « Approuver et envoyer ») ou
appuyez sur ⌘↵ pour approuver. « Refuser », la croix ou Échap refusent ; la
note facultative explique la raison au modèle. Si plusieurs actions attendent,
la fenêtre les présente l'une après l'autre (« 1 sur 2 en attente »). Tant que
vous ne répondez pas, rien ne s'exécute ; si vous arrêtez l'assistante,
l'action est refusée.

### Dans une conversation avec du contenu externe

Quand la conversation contient du contenu externe, chaque fenêtre (une action
à approuver, ou une permission que l'assistante demande) affiche un
avertissement et propose exactement :

- **Oui, cette fois** : cette action seulement ;
- **Oui, toujours, même dans les conversations contaminées** : l'outil
  s'exécute alors sans demander, même dans une conversation contenant du
  contenu externe. La fenêtre demande où l'enregistrer : **Cette
  conversation** ou **Mes réglages par défaut (toutes les conversations)** ;
- **Refuser**.

Cette permission dédiée est à part de vos niveaux : dire « Pour cette
session », ou régler un outil sur « Automatique », dans une conversation sans
contenu externe ne couvre jamais une conversation qui en contient. Dès
qu'une conversation reçoit du contenu externe, les accords « Pour cette
session » donnés avant ne valent plus, une action réglée sur « Automatique »
qui modifie quelque chose demande, et une règle accordée à l'assistante avec
`permissions.request` aussi.

Une permission dédiée répond ensuite aux actions qui vous seraient
demandées, dans les conversations avec ou sans contenu externe :

- celle enregistrée dans vos réglages par défaut couvre toutes les
  conversations, sauf une dont les permissions ont rendu cet outil plus
  strict que les vôtres : sa restriction l'emporte. Celle enregistrée dans
  une conversation couvre cette conversation ;
- seul « Interdit » l'emporte : régler l'outil sur « À confirmer » laisse la
  permission dédiée en place ; révoquez-la dans les listes ci-dessous. Un
  outil qui demande à chaque fois (envoyer un email) continue de demander :
  sa fenêtre ne propose que « Oui, cette fois » ;
- une permission limitée à des dossiers, des comptes ou des destinataires ne
  couvre que les actions qui y restent. « Toujours » garde les limites des
  règles qui fixent le niveau de l'outil ; pour une action hors de ces
  limites, la fenêtre ne propose que « Oui, cette fois » ;
- une permission demandée à « Demander avant chaque appel » garde ses choix
  habituels (« Une fois », « Pour cette conversation ») : elle ne devient
  jamais « toujours » ;
- une conversation incognito ne propose jamais « Mes réglages par défaut » :
  ses permissions restent dans sa mémoire ;
- une page web avec du script écrite depuis une telle conversation demande
  toujours, avec les mots de Kleia, et ne propose que « Oui, cette fois » :
  aucune permission ne la couvre (voir
  [Artefacts](artifacts.md#une-page-avec-du-script-depuis-une-conversation-avec-du-contenu-externe)).

Vous les voyez, les ajoutez et les révoquez dans **Réglages › Permissions**
et dans l'onglet **Permissions** de la conversation, sous **Même
contaminée** (voir [Réglages de la conversation](conversation.md#permissions)).
Pour ne jamais proposer « Oui, toujours » dans ces fenêtres, voir
[Contenu externe](external-content.md#choisir-ce-qui-compte-comme-contenu-externe) :
les permissions dédiées que vous avez réglées s'appliquent toujours.

### Le résumé d'un script

Quand l'action est un script ou une commande, la fenêtre l'affiche en entier,
tel qu'il s'exécutera. Pendant que vous le lisez, le modèle léger en écrit un
résumé en une ou deux phrases, dans la langue de l'interface : « En bref :
supprime tous les fichiers de plus de 1 Go dans Téléchargements. » Seul le
modèle léger l'écrit, jamais le modèle de la conversation. Le résumé ne fait
que vous aider à décider. Un modèle l'a écrit, il peut donc se tromper, et
c'est le script affiché en dessous qui s'exécute. Sans modèle léger, avec
son interrupteur **Résumer les commandes à confirmer** désactivé, ou quand
aucun résumé ne peut être écrit, le script s'affiche seul. L'interrupteur se
trouve dans **Réglages › Modèle léger** (voir
[Configuration](configuration.md#modele-leger)) ; un fichier qui contient
encore l'ancien réglage `explain_commands` y garde son choix.

Un script bash (le module **Bash**, désactivé tant que vous ne l'activez
pas) affiche aussi son dossier, son **Bac à sable** et son **Réseau** :
« Coupé » sauf si vous l'avez autorisé dans les réglages du module. Là où
le système n'a pas de bac à sable et que vous avez autorisé les scripts
sans, le bac à sable indique « Aucun : le script s’exécute avec tous vos
droits ». Un script demande toujours, et seul « Oui, cette fois » le
couvre. Une commande de la GitHub CLI ou de pandoc affiche à la place son
dossier et ce qu'elle fait. Voir [Programmes de votre ordinateur](programs.md).

### Modifier un brouillon d'email

Le brouillon indique l'adresse depuis laquelle l'email part : elle ne peut pas
être changée dans la fenêtre (demandez plutôt à l'assistante d'envoyer depuis
un autre compte). Les destinataires (« À », « Cc », « Cci »), l'objet et le
message peuvent être modifiés ; séparez plusieurs adresses par une virgule ou
un point-virgule. Les adresses sont vérifiées pendant la saisie : une adresse
invalide est signalée sous son champ, et un brouillon sans destinataire le
dit ; dans les deux cas, le bouton d'approbation reste désactivé tant que
vous n'avez pas corrigé.

Une réponse affiche, au-dessus du brouillon, le message auquel elle répond sur
une ligne en lecture seule : « En réponse à », son expéditeur, son objet et le
jour d'envoi. Kleia a retrouvé l'original avant d'ouvrir la fenêtre : la
réponse arrive donc dans la conversation existante du destinataire, et son
objet commence par « Re : ». Ni le message auquel elle répond ni le compte
depuis lequel elle part ne peuvent être changés dans la fenêtre. Si l'original
est introuvable (supprimé entre-temps), la réponse est refusée avant
l'ouverture de la fenêtre ; s'il est supprimé après votre approbation, la réponse
est tout de même envoyée telle que vous l'avez approuvée.

L'email envoyé est la version que vous avez approuvée, revérifiée par Kleia
avant que quoi que ce soit ne parte. L'assistante est informée que vous l'avez
modifié, avec la version qui a été envoyée, afin qu'elle ne reparte pas de sa
propre proposition.

### Modifier l'agenda

La fenêtre dit en une phrase ce que fait la modification : elle ajoute un
événement, modifie ou supprime **seulement cette occurrence** d'un événement
récurrent, ou **toute la série** : chaque occurrence, pas seulement une.
En dessous, elle montre l'événement tel que Kleia l'a lu juste avant de
demander, son début et son agenda. Si l'événement change entre-temps
(quelqu'un le déplace), la modification n'est pas faite : l'assistante est
invitée à relire l'événement.

### Modifier un contact

La fenêtre dit en une phrase ce que fait la modification et dans quel compte
de contacts : elle ajoute un contact, ou modifie le contact que Kleia a lu
juste avant de demander, nommé tel qu'il a été lu. En dessous, elle liste
les champs modifiés. Une liste donnée (emails, téléphones, adresses, sites
web) remplace toute la liste du contact. Si le contact change entre-temps,
la modification n'est pas faite : l'assistante est invitée à relire le
contact.

## Ce que garde le journal

Le journal d'audit de Kleia inscrit chaque action, quelle qu'en soit
l'issue, pour que ce qui a été demandé et accordé puisse être vérifié
ensuite. Il ne garde que des métadonnées : l'outil, qui l'a demandé, votre
décision et l'issue, jamais le contenu de l'action. Pour les permissions, il
garde aussi :

- **chaque demande** de l'assistante : l'outil (sauf si aucun outil ne
  porte ce nom) et le niveau demandés, votre réponse (accordée, refusée, ou répondue sans fenêtre : déjà permise,
  interdite, outil inconnu, demande à chaque fois) et, si elle est accordée,
  sa portée : une fois, cette conversation, ou vos réglages par défaut. La
  raison donnée par l'assistante n'est pas gardée ;
- **chaque permission enregistrée depuis une fenêtre** : une règle accordée
  pour cette conversation, une permission pour une seule fois, une
  approbation « Pour cette session » ou un « Oui, toujours, même dans les
  conversations contaminées » : l'outil, le niveau qu'elle donne, où elle
  vaut, ses limites (dossiers, comptes, destinataires) et si elle vaut même
  quand la conversation est contaminée ;
- **chaque action exécutée sans demander grâce à une permission pour une
  seule fois, une approbation « Pour cette session » ou un « Oui, toujours,
  même dans les conversations contaminées »** : sa décision est
  « accordée » (et non « approuvée » par vous dans une fenêtre), avec la
  portée de la permission, pour savoir laquelle l'a laissée s'exécuter. Une
  règle accordée pour cette conversation est inscrite une fois, avec la
  demande ; elle devient ensuite une règle de la conversation, et les
  actions qu'elle laisse s'exécuter apparaissent comme « automatiques »,
  comme pour toute règle.

Un script bash fait exception : le journal garde le script lui-même, son
code de sortie et la taille de sa sortie, jamais la sortie (voir
[Programmes de votre ordinateur](programs.md#bash)).

En mode incognito, avec l'interrupteur **Journal d'audit** en vigueur, rien
de tout cela n'est inscrit, comme pour toute autre action (voir
[Incognito](incognito.md)).
