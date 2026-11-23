# Modèle local isolé

Un modèle local isolé est un modèle que Kleia exécute lui-même, dans un
processus qui ne peut pas ouvrir de connexion de lui-même. C'est autre chose
que LM Studio ou Ollama, que vous lancez vous-même.

## Ce qu'il vous faut

Deux fichiers que vous avez déjà sur votre ordinateur :

- un **programme** qui sert un modèle, par exemple `llama-server` de
  llama.cpp ;
- un **fichier de modèle** au format GGUF.

Kleia ne télécharge ni n'embarque aucun des deux. Il ne choisit pas de modèle
à votre place.

## Le configurer

Dans **Réglages › Fournisseurs et modèles**, ouvrez la carte **Modèle local
isolé**, renseignez **Programme** et **Fichier du modèle (GGUF)** avec les
chemins des deux fichiers, puis cliquez sur **Enregistrer le modèle**. Il n'y
a ni adresse ni clé d'API à donner.

Kleia vérifie les deux chemins à l'enregistrement. Un refus est expliqué sur
la carte et rien n'est enregistré : un fichier introuvable, ou un fichier de
modèle placé dans un dossier que Kleia garde pour lui. Le modèle apparaît
dans le sélecteur de modèle, sous le nom de son fichier, seulement quand les
deux chemins passent les mêmes vérifications.

## Ce que garantit l'isolation

Tant qu'il tourne, le processus **ne peut pas ouvrir de connexion de
lui-même**, ni vers internet ni vers votre réseau. Kleia lui parle par un
canal privé sur votre ordinateur, le démarre quand une conversation
l'utilise pour la première fois et l'arrête quand la dernière conversation
qui l'utilise le quitte, ou quand Kleia se ferme.

Cela n'est disponible que sur **macOS** pour l'instant. Sur tout autre
système, Kleia refuse de démarrer le modèle et ne démarre rien.

Dans l'en-tête, le modèle porte **Isolé · aucune connexion propre**. C'est
tout ce que dit ce marqueur. Il ne change pas vos permissions.

## Ce que l'isolation ne fait pas

- Un outil que vous avez autorisé peut toujours envoyer des données. Si la
  conversation peut envoyer des e-mails ou chercher sur le web, un e-mail ou
  une recherche peut toujours sortir de votre ordinateur, quel que soit le
  modèle. Voir [Validation](validation.md).
- Passer la conversation à un modèle distant envoie son historique à ce
  fournisseur. Kleia vous demande une fois avant de le faire.

## Vitesse

Le modèle tourne sur le processeur seul : il peut être plus lent que LM
Studio, Ollama ou un modèle distant, surtout avec un gros fichier de modèle.

## En quoi il diffère des autres

- **LM Studio et Ollama** tournent hors de Kleia : Kleia ne les démarre pas
  et ne les confine pas. Leurs cartes et leur groupe dans le sélecteur de
  modèle indiquent **Non isolé**.
- Le **[mode incognito](incognito.md)** empêche Kleia d'enregistrer une
  conversation. Il ne confine pas un processus qui envoie des données au
  dehors, et l'isolation n'empêche pas l'enregistrement.
