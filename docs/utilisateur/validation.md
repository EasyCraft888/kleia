# Valider les actions

Chaque outil de Kleia (lire un fichier, envoyer un email, supprimer une
tâche…) a un niveau de validation. **Vous seul** le décidez ; ni le modèle ni
un plugin ne peut le changer.

## Les trois niveaux

| Niveau | Ce qui se passe |
| --- | --- |
| Automatique | L'action s'exécute sans vous demander. |
| À confirmer | Kleia s'arrête et vous montre l'action avant de l'exécuter. |
| Interdit | L'outil n'est même pas proposé au modèle. |

Les modules sont livrés avec des réglages prudents. Un outil de plugin est
toujours « à confirmer » tant que vous n'avez rien changé.

## Defaults of the built-in tools

- `email.list`, `email.search` and `email.read` only read your mail and never
  mark a message as read: they run automatically, even in a conversation
  with external content. What they return is external content: the
  conversation is then treated as such.
- A rule of yours always wins: `email.read` set to "Ask" asks before every
  read.

## Accepter ou refuser

Quand une action est « à confirmer », une fenêtre la décrit : l'outil, ses
arguments et, si un plugin est en jeu, toute la chaîne d'appel (par exemple
« le plugin Docker veut envoyer cet email »).

### Refuser

Refuser n'interrompt pas la conversation : Kleia apprend que vous avez dit non
et peut proposer une autre façon de faire.

### Arrêter

Vous pouvez arrêter Kleia à tout moment, même au milieu d'une suite d'actions.

## Régler les niveaux

Les niveaux se règlent outil par outil (`files.delete`) ou par famille
(`files.*`, `email.*`). Voir [Configuration](configuration.md#regles-de-validation).

## The validation dialog

When an action waits for you, a dialog opens over the window:

- **the action in plain words** ("Send an email to Julien Morel", "Delete 5
  files (1.8 GB)"), then who asks for it: the assistant, or a plugin it
  called;
- **why you are asked**: the tool is set to "Ask" in your settings, or the
  conversation contains external content;
- **what will be done**: an email draft whose subject and message you can
  edit, the list of files, where you uncheck those to keep, or, for other
  actions, a form with the action's details that you can correct before
  approving;
- **the scope**: "Once", or "For this session" to stop asking for this tool
  in this conversation. In a conversation with external content, only "Once"
  is available.

Click the precise action button (for example "Approve and send") or press
⌘↵ to approve. "Refuse", the cross or Esc refuse; the optional note tells the
model why. If several actions wait, the dialog shows them one after the
other ("1 of 2 pending"). As long as you do not answer, nothing runs; if you
stop the assistant, the action is refused.
