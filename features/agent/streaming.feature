# language: fr
Fonctionnalité: Flux d'événements de l'agent
  L'interface suit la boucle au fil de l'eau : texte du modèle, appels
  d'outils, validations et fin du traitement lui sont émis dans l'ordre où ils
  se produisent.

  Contexte:
    Étant donné les règles suivantes :
      | motif        | niveau      |
      | email.*      | automatique |
      | files.delete | à confirmer |
    Et un outil "email.read" en lecture seule dont la sortie est non fiable
    Et un outil "files.delete" à effet de bord

  @E3-6
  Scénario: texte, appels d'outils, validation et fin sont émis dans l'ordre
    Étant donné l'utilisateur approuve
    Et le modèle répond successivement :
      | tour | réponse                            |
      | 1    | texte "Je regarde."                |
      | 1    | appel email.read                   |
      | 1    | appel files.delete {"path":"a.md"} |
      | 2    | texte "C'est"                      |
      | 2    | texte " fait."                     |
    Quand l'utilisateur envoie "Lis mes mails puis supprime a.md"
    Alors les événements suivants sont émis, dans l'ordre :
      | événement           | détail                 |
      | texte               | Je regarde.            |
      | appel d'outil       | email.read             |
      | fin d'appel         | email.read : réussi    |
      | contamination       |                        |
      | appel d'outil       | files.delete           |
      | validation demandée | files.delete           |
      | validation résolue  | approuvée              |
      | fin d'appel         | files.delete : réussi  |
      | texte               | C'est                  |
      | texte               | fait.                  |
      | fin                 | succès                 |

  @E3-6
  Scénario: un refus puis une erreur du modèle sont émis, et la fin signale l'erreur
    Étant donné l'utilisateur refuse avec la note "non"
    Et le modèle répond successivement :
      | tour | réponse                            |
      | 1    | appel files.delete {"path":"a.md"} |
      | 2    | échec "connexion perdue"           |
    Quand l'utilisateur envoie "Supprime a.md"
    Alors les événements suivants sont émis, dans l'ordre :
      | événement           | détail                 |
      | appel d'outil       | files.delete           |
      | validation demandée | files.delete           |
      | validation résolue  | refusée                |
      | fin d'appel         | files.delete : refusé  |
      | fin                 | erreur                 |
    Et la demande s'arrête avec le message "connexion perdue"
