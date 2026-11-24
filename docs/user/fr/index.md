# Bienvenue dans Kleia

Kleia est une assistante de direction qui travaille sur votre ordinateur :
elle prend des notes, tient vos listes de tâches, lit et prépare vos emails,
range vos fichiers et cherche sur le web.

## Comment Kleia agit

Kleia s'appuie sur un modèle d'IA (Claude, OpenAI, un modèle via OpenRouter ou
un modèle local avec LM Studio ou Ollama). Le modèle ne fait que **proposer** des actions :
c'est l'application, sur votre machine, qui les exécute.

- Vos fichiers ne quittent votre ordinateur que si leur contenu est envoyé au
  modèle pour répondre à votre demande.
- Avec un modèle local, rien ne sort de votre machine.

## Vous gardez la main

Chaque action passe par la politique de validation que **vous** fixez :
certaines s'exécutent seules, d'autres attendent votre accord, d'autres sont
interdites. Voir [Valider les actions](validation.md).

Quand une conversation contient du contenu venu de l'extérieur (un email, une
page web), Kleia redouble de prudence. Voir
[Contenu externe](external-content.md).

## Pour commencer

1. Choisissez un fournisseur de modèle et enregistrez sa clé :
   [Configuration](configuration.md#fournisseurs-de-modeles).
2. Écrivez votre demande dans la conversation, comme à une assistante.

Vous ne savez pas comment faire quelque chose dans Kleia ? Demandez-le à
l'assistante : elle consulte ce guide pour vous répondre et vous indique la
page utilisée.
