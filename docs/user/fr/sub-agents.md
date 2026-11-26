# Sous-agents

Pour une tâche large, comme comparer plusieurs notes ou chercher dans
quelques sources, l'assistante peut confier une partie du travail à un
**sous-agent**. Un sous-agent est un assistant qui travaille sur cette seule
tâche, puis rend sa réponse à l'assistante. Votre conversation garde la
réponse, pas chacune des étapes qui y ont mené.

## Comment se passe une délégation

L'assistante choisit le nom du sous-agent (par exemple `research`), rédige sa
tâche et lui donne certains de ses propres outils, par exemple seulement la
lecture des notes. Elle peut aussi choisir un autre de vos modèles ; sinon le
sous-agent utilise le modèle de la conversation.

- Le sous-agent part de la tâche seule. Il ne voit pas la conversation.
- Il ne peut utiliser que les outils qu'on lui a donnés, et ne vous pose
  jamais de questions.
- Il ne peut pas confier de travail à un autre sous-agent.
- Il peut chercher dans vos [souvenirs](memory.md), mais n'en enregistre
  jamais. Quand sa réponse mérite d'être gardée au-delà de la conversation,
  l'assistante l'enregistre elle-même, une fois au plus par conversation.

## Les agents standard

Kleia fournit trois agents prêts à l'emploi. Plutôt que de choisir elle-même
les outils, l'assistante peut lancer l'un d'eux par son nom : le sous-agent
travaille alors selon les instructions propres à cet agent, avec ses outils.

| Agent | Ce qu'il fait | Ses outils |
|---|---|---|
| `research` | Cherche sur le web, dans vos notes et vos fichiers, puis rend ses résultats, chacun avec sa source. | recherche web et lecture de pages, notes, recherche dans les connaissances, fichiers (en lecture) |
| `review` | Relit un document, une note ou un brouillon et signale ses erreurs, ses manques et ce qu'il faut améliorer, du plus important au moins important. Il ne modifie rien lui-même. | fichiers et notes (en lecture), recherche dans les connaissances, recherche web et lecture de pages |
| `summary` | Résume des documents, des notes, des e-mails ou des pages en une synthèse courte et fidèle, avec les actions et les échéances qu'ils contiennent. | fichiers et notes (en lecture), recherche et lecture des e-mails, lecture de pages |

- Un agent ne reçoit que les outils de sa liste dont vous disposez à ce
  moment : quand un module est désactivé (recherche web, e-mail), ses outils
  sont écartés. Un agent à qui il ne reste aucun outil ne peut pas être
  lancé.
- Le modèle que l'assistante indique pour la délégation l'emporte ; sinon le
  sous-agent utilise le modèle de la conversation.
- Un agent standard suit toutes les règles ci-dessous, comme n'importe quel
  sous-agent.

### Désactiver un agent

Chaque agent standard est activé tant que vous ne le désactivez pas. Dans
**Réglages › Sous-agents**, la liste **Agents** montre chaque agent, marqué
**Standard**, avec sa description et un interrupteur. Un interrupteur est
enregistré aussitôt et s'applique dès votre prochain message, sans
redémarrage : un agent désactivé n'est plus proposé à l'assistante, et une
délégation vers lui est refusée. Réactivez-le de la même façon. Les
interrupteurs sont gardés dans le fichier de configuration (voir
[Configuration](configuration.md#sous-agents)).

## Vos propres agents

À côté des agents standard, vous pouvez écrire les vôtres. Dans **Réglages ›
Sous-agents**, cliquez sur **Nouvel agent** et remplissez :

- **Nom** : comment l'assistante le démarre, en lettres minuscules, chiffres
  et tirets, 32 caractères au plus (`weekly-digest`). Ce ne doit pas être le
  nom d'un agent standard ni d'un autre de vos agents.
- **Description** : ce qu'il fait, en une phrase ; l'assistante la lit pour
  choisir l'agent.
- **Outils** : les outils qu'il peut utiliser, parmi ceux de l'assistante en
  ce moment. Les outils qu'un sous-agent ne reçoit jamais (déléguer,
  attendre ou arrêter un sous-agent, vous poser une question, enregistrer un
  souvenir) ne sont pas proposés.
- **Modèle** : l'un de vos modèles, ou **Le modèle de la conversation**.
- **Instructions** : ce qu'est l'agent et comment il travaille.

**Enregistrer l'agent** le vérifie d'abord : un nom déjà pris, ou un outil
que l'assistante n'a pas, est refusé avec sa raison, et rien n'est
enregistré. Votre agent apparaît alors dans la liste **Agents**, marqué
**À vous**, activé tant que vous ne le désactivez pas, et l'assistante le
démarre par son nom comme un agent standard, avec les outils de sa liste
que vous avez en ce moment.

- **Modifier** ouvre l'agent dans l'éditeur ; le renommer garde son
  interrupteur.
- **Supprimer** vous demande de confirmer, puis retire l'agent et son
  interrupteur.

Chaque agent est un fichier à part, `<nom>.md` dans le dossier `agents` du
dossier de configuration, lisible par vous seul (voir
[Configuration](configuration.md#les-fichiers-de-vos-agents)). Vous pouvez
le modifier avec n'importe quel éditeur de texte : Kleia le relit dès votre
prochain message. Un fichier que Kleia ne peut pas lire comme un agent (sans
description, un nom différent de celui du fichier, un outil qu'un sous-agent
ne reçoit jamais) apparaît dans la liste avec sa raison, avec **Modifier**
et **Supprimer**, et n'est jamais proposé à l'assistante. Un outil d'un
module que vous avez désactivé depuis ne rend pas l'agent invalide : il est
seulement laissé de côté, comme pour un agent standard. Votre agent ne
reçoit jamais plus que ce qu'a l'assistante.

### Écrire un agent avec de l'aide

Dans l'éditeur d'un nouvel agent, **Écrire avec de l'aide** laisse votre
modèle par défaut en rédiger un premier brouillon. Décrivez avec vos mots
l'agent que vous voulez (« un agent qui résume ce qui a changé dans mes
notes chaque semaine », 2 000 caractères au plus), puis cliquez sur
**Rédiger**. Pendant que le modèle écrit, le bouton affiche
**Rédaction…**. Le brouillon remplit ensuite l'éditeur : un nom, une
description, les outils, un modèle et les instructions.

- Le brouillon n'est qu'une proposition : **rien n'est enregistré** tant que
  vous ne cliquez pas sur **Enregistrer l'agent**, qui le vérifie comme
  n'importe lequel de vos agents (un nom déjà pris est refusé à ce
  moment-là). Relisez-le et changez d'abord ce que vous voulez.
- Le modèle ne choisit que parmi les outils qu'un sous-agent peut recevoir
  et vos modèles : un outil que l'assistante n'a pas, ou qu'un sous-agent ne
  reçoit jamais, est laissé de côté, de même qu'un modèle que vous n'avez
  pas (l'agent utilise alors le modèle de la conversation).
- Le modèle est appelé une fois, sans aucun outil : il ne peut agir sur
  rien, il écrit seulement le brouillon.
- L'appel compte comme les autres dans l'écran des coûts et le budget
  mensuel, hors de toute conversation.
- **Annuler** ferme la fenêtre et laisse l'éditeur tel qu'il était. Quand la
  réponse du modèle n'est pas un agent, ou qu'aucun modèle n'est
  configuré, la fenêtre le dit et vous pouvez réessayer.

Écrire avec de l'aide n'est proposé que pour un nouvel agent, pas quand vous
en modifiez un.

## Les sous-agents travaillent en arrière-plan

Un sous-agent travaille à côté de l'assistante : l'assistante lui confie la
tâche et poursuit aussitôt, puis attend sa réponse quand elle en a besoin.
Elle peut lancer plusieurs sous-agents qui travaillent côte à côte, par
exemple l'un sur le compte rendu et l'autre sur le budget, et arrêter celui
dont elle n'a plus besoin. L'échec d'un sous-agent n'arrête jamais les
autres.

Dans la réponse, chaque sous-agent a son bloc (`core.delegate`), qui reste
**En cours** tant que le sous-agent travaille, puis montre comment il a
fini : **Réussi**, **Erreur** ou **Arrêté**. Ses validations s'affichent sur
son propre bloc, même quand deux sous-agents demandent le même outil. Quand
l'assistante attend ses sous-agents, la réponse montre une simple ligne,
« En attente de minutes et budget ».

## Suivre et annuler un sous-agent

Tant qu'un sous-agent travaille, son bloc montre son nom, le modèle sur
lequel il tourne et ce qu'il fait : l'outil qu'il exécute (`notes.read`),
**Réflexion** entre deux outils, ou **En attente de votre confirmation**
quand l'une de ses actions vous attend. Cliquez sur **Annuler** dans le bloc
pour annuler ce seul sous-agent : le bloc indique **Annulé par vous**,
l'assistante l'apprend à sa prochaine attente, et votre demande comme les
autres sous-agents continuent. Ce que le sous-agent a déjà dépensé est
gardé. Une validation qu'il attendait quitte la fenêtre de validation. Une
fois le sous-agent terminé, Annuler disparaît.

Le bouton **Arrêter** de la conversation arrête toujours toute la demande,
et chaque sous-agent avec elle.

Le nombre de sous-agents qui travaillent en même temps dans une conversation
se règle dans **Réglages › Sous-agents** : de 1 à 8, 3 par défaut (voir
[Configuration](configuration.md#sous-agents)). Au-delà, l'assistante est
priée d'attendre qu'un sous-agent ait fini.

Une conversation sur un modèle local ne délègue qu'à des modèles locaux : ce
qui reste sur votre machine n'en sort pas par un sous-agent.

## Vos règles s'appliquent toujours

Un sous-agent n'a aucun droit propre. Chacune de ses actions suit vos niveaux
de validation, comme celles de l'assistante (voir [Validation](validation.md)).
Quand l'une de ses actions vous est demandée, la fenêtre le nomme dans la
chaîne d'appel : « Assistant › sous-agent « research » › notes.create ». Si
vous refusez, le sous-agent en est informé et poursuit sans.

Déléguer (`core.delegate`), attendre les sous-agents
(`core.subagent_wait`) et en arrêter un (`core.subagent_stop`) s'exécutent
automatiquement par défaut. Vous pouvez les régler sur « À confirmer » ou
« Interdit » comme tout autre outil.

## Limites

- Arrêter votre demande arrête aussi tous les sous-agents.
- Un sous-agent qui travaille encore à la fin de la réponse est arrêté : son
  bloc indique « Arrêté : la réponse s'est terminée », et ses coûts sont
  gardés.
- Un sous-agent fait au plus 10 appels au modèle. Il s'arrête alors, et
  l'assistante apprend qu'il n'a pas terminé.
- Un sous-agent peut travailler jusqu'à 10 minutes, y compris le temps que
  vous mettez à répondre à ses validations.
- Un sous-agent a son propre brouillon, vide au départ. Il est supprimé
  quand le sous-agent termine ou s'arrête, et le brouillon de la conversation
  reste tel quel.

## Coûts

Chaque appel au modèle d'un sous-agent compte sur votre conversation, sur le
modèle du sous-agent, même s'il ne termine pas. Vous le voyez dans la ligne
de consommation sous la réponse, le total de la conversation, l'écran des
coûts et le budget mensuel (voir [Interface](interface.md#couts)). Un budget
atteint envoie son alerte ; il n'arrête pas le sous-agent.

## Contenu externe

Un sous-agent d'une conversation contenant du contenu externe démarre avec
les mêmes restrictions. Quand un sous-agent lit du contenu externe (une page
web, un email), sa réponse compte comme du contenu externe, et la
conversation est traitée comme telle dès que l'assistante lit cette réponse
(voir [Contenu externe](external-content.md)). C'est vrai même pour une source
que vous avez épargnée dans **Réglages › Contamination** : Kleia ne peut pas
savoir de quelle source vient la réponse du sous-agent.
