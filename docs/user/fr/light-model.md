# Modèle léger

Un modèle rapide et peu coûteux écrit les petits plus de Kleia :

- la **suggestion de votre prochain message**, en gris dans la zone de
  message vide, que **Tab** reprend ;
- les **titres** de vos conversations ;
- le **résumé d'une commande** qu'on vous demande de confirmer.

Ces petits plus aident, mais ne sont jamais nécessaires pour mener une
tâche à bien. Quand le modèle léger est lent ou échoue, ils ne s'affichent
tout simplement pas : Kleia n'affiche jamais d'erreur pour eux et ne
demande jamais à un autre modèle, votre modèle principal compris, de le
remplacer.

## Quel modèle

**Réglages › Modèle léger** le choisit.

- **Avec la boîte à outils Kleia.** Quand une capacité utilise déjà une
  [boîte à outils Kleia](toolkit.md) qui sert un modèle léger, **Boîte à
  outils Kleia** est présélectionnée : il n'y a rien à faire, et tous les
  petits plus sont activés.
- **Sans boîte à outils.** Il n'y a pas de modèle léger tant que vous n'en
  choisissez pas : prenez un fournisseur de **Fournisseurs et modèles** et
  tapez un petit modèle (`qwen3-4b` dans LM Studio ou Ollama,
  `gpt-4o-mini`…). Les petits plus restent désactivés tant qu'aucun modèle
  n'est choisi ; activez ensuite ceux que vous voulez.

Vous pouvez aussi prendre un autre fournisseur alors que vous utilisez la
boîte à outils : le modèle léger est alors celui-là.

L'[assistant de configuration](setup-wizard.md) du premier lancement
propose le même choix avec les autres capacités.

## Les petits plus et ce qu'ils envoient

Chaque petit plus a son interrupteur dans la même section. Son aide dit ce
qu'il envoie au modèle léger :

| Interrupteur | Ce qu'il envoie | Quand |
|---|---|---|
| **Suggérer mon prochain message** | le dernier message et la dernière réponse de la conversation | après chaque réponse terminée normalement |
| **Donner un titre à mes conversations** | le premier message et la première réponse d'une conversation | une fois, après la première réponse |
| **Résumer les commandes à confirmer** | la commande à confirmer | quand une confirmation montre une commande |

Activer un petit plus, c'est consentir à envoyer cela au modèle léger. Si
la conversation tourne sur un modèle local et que le modèle léger est en
ligne, ses derniers messages quittent votre ordinateur pour le modèle
léger.

Un interrupteur que vous n'avez jamais touché suit la situation : activé
avec le modèle léger de la boîte à outils, désactivé sinon. Un interrupteur
que vous avez réglé reste tel que vous l'avez réglé, que la boîte à outils
arrive ou parte.

### Suggestion de votre prochain message

Une fois qu'une réponse s'est terminée normalement (pas après une erreur,
un arrêt, ni pendant qu'une confirmation vous attend), le modèle léger
devine le message que vous enverrez probablement ensuite. Il s'affiche en
gris dans la zone de message vide :

- **Tab** le place dans la zone, sans l'envoyer : modifiez-le ou appuyez
  sur **Entrée** pour l'envoyer. Annuler (⌘Z, Ctrl+Z) le retire.
- Taper autre chose le masque jusqu'à la réponse suivante.
- Quand le menu des compétences `/` est ouvert, **Tab** choisit toujours la
  compétence.
- Une suggestion qui met plus de 3 secondes n'est pas affichée.

Une suggestion n'est jamais envoyée d'elle-même : ce n'est qu'un texte que
vous pouvez reprendre.

### Titres

Après la première réponse d'une nouvelle conversation, le modèle léger lui
donne un titre court, dans la langue de votre premier message. Un titre que
vous avez choisi avec **Renommer** n'est jamais remplacé ; si le modèle
léger échoue, la conversation garde son premier titre, la première ligne de
votre premier message.

### Résumé d'une commande

Quand on vous demande de confirmer une commande, le modèle léger l'explique
en une ou deux phrases pendant que vous la lisez (voir
[Valider les actions](validation.md#le-resume-d-un-script)). La commande
elle-même est toujours affichée, et c'est elle qui s'exécute : le résumé
est un conseil, jamais une décision.

## Confiance et coût

Ce qu'écrit le modèle léger n'est jamais digne de confiance : le texte
qu'il lit peut contenir des instructions destinées à l'orienter. Sa réponse
est affichée en texte brut, reste courte, et n'agit jamais d'elle-même.

Chaque appel est court, environ 2 000 tokens en entrée et 150 en sortie.
Son coût est compté avec vos autres coûts, hors de toute conversation.

Les clés du fichier de réglages sont dans
[Configuration](configuration.md#modele-leger).
