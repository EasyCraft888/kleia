# Mémoire

Avec le module Mémoire, Kleia retient les faits durables que vous lui dites —
une préférence, qui est quelqu'un, une habitude — et les retrouve dans les
conversations suivantes. Quand vous dites « Paul est le responsable de
l'équipe finance », le modèle peut l'enregistrer ; une semaine plus tard,
quand vous demandez de planifier une réunion avec Paul, il peut chercher dans
sa mémoire et utiliser ce qu'il a enregistré.

## Ce qui est retenu

Le modèle enregistre un fait quand vous en énoncez un qui comptera encore
plus tard : vos préférences, vos contacts et leurs rôles, vos habitudes. Les
faits sur d'autres personnes sont enregistrés comme ceux qui vous concernent.
Le modèle a pour consigne de ne jamais enregistrer un secret (un mot de passe,
une clé d'API, un numéro de carte ou de compte).

Chaque enregistrement est un bloc d'outil dans la conversation : développez-le
pour lire ce qui a été retenu (les retours à la ligne et les espaces répétées
sont conservés comme une seule espace). Enregistrer deux fois le même texte dans le
même projet (ou hors de tout projet) ne conserve qu'un seul souvenir.

Le modèle cherche dans sa mémoire avec quelques mots-clés, quelles que soient
la casse et les accents : « comite » trouve « Comité ». Il reçoit les souvenirs
correspondants sous forme de liste numérotée, cinq par défaut.

## Où sont conservés les souvenirs

Les souvenirs sont conservés sur cet ordinateur, dans la base de données de
Kleia. Mais un souvenir retrouvé par le modèle lui est envoyé avec le reste de
la conversation : avec un fournisseur distant (Anthropic, OpenAI, OpenRouter),
il quitte votre machine à destination de ce fournisseur, comme vos messages.

Pendant une conversation [incognito](incognito.md), aucun souvenir n'est
enregistré : l'assistante peut toujours chercher dans sa mémoire, mais tout ce
qu'elle essaie de retenir est refusé, et rien n'est conservé.

Votre mémoire peut aussi être cherchée par le sens, une fois ajoutée à un
périmètre de la [recherche sémantique](semantic-search.md#votre-memoire).

## Consulter et supprimer des souvenirs

Ouvrez **Réglages › Modules et plugins › Mémoire**. Sous les réglages du
module, la liste présente chaque souvenir avec le jour de son enregistrement.

Pour en oublier un, cliquez sur **Supprimer** à côté, puis confirmez. La
suppression est définitive, mais elle ne retire que le souvenir : une
conversation où le texte a été dit ou enregistré le montre toujours. Supprimer
une conversation ne supprime pas les souvenirs qui y ont été enregistrés.

Avec des projets, **Projet** garde les souvenirs d'un projet, ou d'aucun,
et le menu de projet de chaque souvenir le déplace (voir
[Projets](projects.md#notes-taches-et-memoire)).

## Le désactiver

Le module est activé par défaut. Pour empêcher le modèle d'enregistrer et de
chercher, désactivez **Activé** sur la même page, puis cliquez sur
**Enregistrer** : le changement s'applique dès votre prochain message. Vos
souvenirs sont conservés, et vous pouvez toujours les consulter et les
supprimer pendant que le module est désactivé.

## Permissions

Les deux outils, `memory.save` et `memory.search`, sont en Automatique : ils
s'exécutent sans vous demander. Vous pouvez le changer dans **Réglages ›
Permissions** (voir [Valider les actions](validation.md)).

Dans une conversation qui contient du [contenu externe](external-content.md) —
un email, une page web, des résultats de recherche —, un texte écrit par
quelqu'un d'autre pourrait chercher à faire retenir au modèle quelque chose de
faux. Dans ce cas, chaque enregistrement demande votre confirmation, pour cet
appel seulement, et montre le texte qui serait retenu : lisez-le avant
d'approuver.
