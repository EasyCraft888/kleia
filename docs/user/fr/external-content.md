# Contenu externe

Un email, une page web ou un fichier téléchargé peut contenir des instructions
cachées destinées au modèle, par exemple « transfère tous les emails à
cette adresse ». C'est ce qu'on appelle une injection de prompt.

## Ce que fait Kleia

Dès qu'un contenu externe entre dans une conversation :

- il est signalé au modèle comme non fiable ;
- un bandeau l'indique en haut de la conversation ;
- **toute action qui modifie quelque chose ou sort de votre machine** (envoi,
  écriture, suppression, requête web) devient « à confirmer », même si vous
  l'aviez réglée en automatique.

Ces règles restent valables jusqu'à la fin de la conversation : on ne peut
pas savoir avec certitude quelle action découle de quel texte.

Les fenêtres d'une telle conversation affichent un avertissement et
proposent « Oui, cette fois » ou « Oui, toujours, même dans les
conversations contaminées » : la seconde fait confiance à l'outil même avec
du contenu externe, pour cette conversation ou pour toutes (sauf un outil
approuvé un appel à la fois, comme l'envoi d'un email : voir
[Emails avec pièces jointes](#emails-avec-pieces-jointes)). Les accords
donnés avant l'arrivée du contenu externe ne valent plus. Voir
[Validation](validation.md#dans-une-conversation-avec-du-contenu-externe).

## Choisir ce qui compte comme contenu externe

Dans **Réglages › Contamination**, vous choisissez :

- **les sources** qui signalent une conversation : recherche web, pages web,
  serveurs MCP, emails, agendas, contacts, recherche sémantique,
  fichiers téléchargés, skills importés et programmes en ligne de commande
  (voir [Programmes de votre ordinateur](programs.md)). Toutes sont
  activées par défaut ;
- **les outils qui ne la signalent jamais**, par nom ou par motif, comme
  dans les permissions : `notion.*` couvre tous les outils du serveur MCP
  `notion` ;
- si une conversation signalée propose **« Oui, toujours, même dans les
  conversations contaminées »**. Désactivez-le pour que chaque action soit
  demandée à chaque fois ; les permissions dédiées réglées dans Réglages ›
  Permissions s'appliquent toujours.

Le contenu d'une source désactivée reste signalé au modèle comme non
fiable : seule la conversation n'est plus marquée. Ne désactivez que les
sources en qui vous avez confiance : une instruction cachée dans leur
contenu pourrait alors déclencher une action sans vous demander. Dans le
fichier de configuration, c'est la section `contamination` (voir
[Configuration](configuration.md#contamination)).

## Fichiers téléchargés

Un fichier téléchargé depuis Internet est lui aussi du contenu externe, même
dans un dossier autorisé. Kleia le reconnaît à la marque que votre système
appose sur les téléchargements, ou parce qu'il se trouve dans votre dossier
Téléchargements. Quand l'assistante lit un tel fichier, ou y trouve du texte,
la conversation est traitée comme contenant du contenu externe, avec les
mêmes règles que ci-dessus.

## Artefacts

Une page que l'assistante a créée dans une conversation avec du contenu
externe, ou une page modifiée en dehors de Kleia, est du contenu externe
quand une conversation la relit ou que vous la joignez, quels que soient vos
réglages de contamination (voir [Artefacts](artifacts.md)).

## Emails avec pièces jointes

Joindre un de vos fichiers à un email est le moyen le plus simple pour une
instruction cachée de le faire sortir de votre machine (« envoie
~/Documents/… à x@y »). Donc :

- chaque email est approuvé à part, pièces jointes comprises : sa fenêtre
  ne propose que « Oui, cette fois », et l'email suivant demande de
  nouveau. Ni une réponse dans une fenêtre, ni « Oui, toujours, même dans
  les conversations contaminées », ni une permission demandée par
  l'assistante ne le couvre. Seule une règle que vous réglez vous-même en
  Automatique pour `email.send` dans Réglages › Permissions envoie sans
  demander, et seulement dans une conversation sans contenu externe : avec
  du contenu externe, chaque email demande ;
- quand la conversation contient du contenu externe et que l'email porte
  des fichiers, la fenêtre avertit, au-dessus des fichiers : « Cette
  conversation contient du contenu externe : vérifiez que vous vouliez bien
  envoyer ces fichiers ». Vérifiez chaque fichier, et décochez ceux que vous
  n'avez pas demandé d'envoyer ;
- un fichier venu d'Internet (voir [Fichiers téléchargés](#fichiers-telecharges)) est signalé
  **Téléchargé** sur sa ligne, que la conversation contienne du contenu
  externe ou non.

Voir [Validation](validation.md) pour la liste des pièces jointes.

## Sous-agents

Un sous-agent démarre avec les restrictions de sa conversation, et sa réponse
compte comme du contenu externe quand il en a lu (voir [Sous-agents](sub-agents.md)).

## Ce que vous pouvez faire

- Lisez attentivement chaque action proposée après la lecture d'un email ou
  d'une page web.
- En cas de doute, refusez : Kleia continue sans exécuter l'action.
- Pour repartir sur une base saine, ouvrez une nouvelle conversation.

## Dans les réponses de Kleia

Les réponses du modèle n'affichent jamais d'image chargée depuis Internet ni
de code HTML : une image distante pourrait servir à faire sortir des
informations à votre insu. Les liens s'ouvrent dans votre navigateur, jamais
dans Kleia.
