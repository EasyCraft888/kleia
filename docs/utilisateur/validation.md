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
- `email.send` sends an email: it asks you by default, and nothing leaves
  before you approve. Each approval covers **one email only**: "For this
  session" is never offered, and the next email asks again. In a conversation
  with external content it asks even if you set it to "Automatic".
- The window shows the address the email leaves from. A reply always leaves
  from the account the original was received on. For a new email with
  several accounts, the assistant must name one; with a single account, it
  is filled in for you.
- Once sent, a copy of the email is saved in your Sent folder, with its Bcc
  recipients. If that copy fails, the email is still sent and the assistant
  tells you why (see [Copy of sent emails](configuration.md#copy-of-sent-emails)).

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
  files (1.8 GB)", "Move draft.md to archive/draft.md"), then who asks for
  it: the assistant, or a plugin it called;
- **why you are asked**: the tool is set to "Ask" in your settings, or the
  conversation contains external content;
- **what will be done**: an email draft you can edit, the list of files,
  where you uncheck those to keep, or, for other actions, a form with the
  action's details that you can correct before approving;
- **the scope**: "Once", or "For this session" to stop asking for this tool
  in this conversation. In a conversation with external content, only "Once"
  is available, and some actions (sending an email) are always "Once".

Click the precise action button (for example "Approve and send") or press
⌘↵ to approve. "Refuse", the cross or Esc refuse; the optional note tells the
model why. If several actions wait, the dialog shows them one after the
other ("1 of 2 pending"). As long as you do not answer, nothing runs; if you
stop the assistant, the action is refused.

### Editing an email draft

The draft shows the address the email leaves from: it cannot be changed in
the dialog (ask the assistant to send from another account instead). The
recipients ("To", "Cc", "Bcc"), the subject and the message can be edited;
separate several addresses with a comma or a semicolon. Addresses are
checked as you type: an invalid address is pointed out under its field, and
a draft without any recipient says so; in both cases the approve button
stays disabled until you fix it.

A reply shows, above the draft, the message it answers on one read-only
line: "In reply to", its sender, its subject and the day it was sent.
Kleia looked the original up before opening the window, so the reply lands
in the recipient's existing conversation, and its subject starts with
"Re:". Neither the message it answers nor the account it leaves from can be
changed in the dialog. If the original can no longer be found (deleted in
the meantime), the reply is refused before the window opens; if it is
deleted after you approve, the reply is still sent as approved.

The email sent is the version you approved, checked again by Kleia before
anything leaves. The assistant is told you edited it, with the version that
was sent, so it does not go on from its own proposal.
