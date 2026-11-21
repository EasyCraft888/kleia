# language: fr
Fonctionnalité: Exécution complète d'une Command
  Execute déroule toujours les mêmes étapes, dans le même ordre : intégrité,
  arguments, permission, refus si interdit, validation si à confirmer,
  exécution avec délai maximum, journal quelle que soit l'issue, marquage du
  résultat non fiable.

  Contexte:
    Étant donné une règle "files.read" au niveau "automatique"
    Et une règle "files.write" au niveau "à confirmer"
    Et une règle "files.delete" au niveau "interdit"
    Et un outil "files.read" en lecture seule
    Et un outil "files.write" à effet de bord
    Et un outil "files.delete" à effet de bord

  @E2-6
  Scénario: un outil à confirmer passe par la validation, l'exécution puis le journal
    Étant donné l'utilisateur approuve
    Quand le modèle appelle "files.write"
    Alors l'appel se termine par "réussi"
    Et les étapes se déroulent dans l'ordre :
      | validation               |
      | exécution de files.write |
      | journal                  |

  @E2-6
  Scénario: un outil interdit n'est ni validé ni exécuté, mais il est journalisé
    Quand le modèle appelle "files.delete"
    Alors l'appel se termine par "interdit"
    Et les étapes se déroulent dans l'ordre :
      | journal |

  @E2-6
  Scénario: un refus est renvoyé au modèle avec la note de l'utilisateur
    Étant donné l'utilisateur refuse avec la note "utilise plutôt le dossier Brouillons"
    Quand le modèle appelle "files.write"
    Alors l'appel se termine par "refusé"
    Et le modèle reçoit un message contenant "utilise plutôt le dossier Brouillons"
    Et l'outil "files.write" n'est pas exécuté

  @E2-6
  Scénario: sans réponse de l'utilisateur, la demande vaut refus
    Étant donné l'utilisateur ne répond pas
    Quand le modèle appelle "files.write"
    Alors l'appel se termine par "refusé"
    Et l'outil "files.write" n'est pas exécuté

  @E2-6
  Plan du scénario: chaque issue laisse une entrée au journal
    Étant donné <situation>
    Quand le modèle appelle "<outil>" avec <arguments>
    Alors l'appel se termine par "<issue>"
    Et le journal enregistre l'appel avec la décision "<décision>" et l'issue "<journal>"

    Exemples:
      | situation                                                 | outil        | arguments | issue         | décision    | journal       |
      | l'outil "files.read" répond "contenu"                     | files.read   | {}        | réussi        | automatique | succès        |
      | l'outil "files.read" échoue avec "disque illisible"       | files.read   | {}        | échec         | automatique | erreur        |
      | l'outil "files.read" dure plus longtemps que le délai maximum | files.read | {}      | délai dépassé | automatique | délai dépassé |
      | l'utilisateur approuve                                    | files.write  | {}        | réussi        | approuvé    | succès        |
      | l'utilisateur refuse                                      | files.write  | {}        | refusé        | refusé      | non exécuté   |
      | l'utilisateur approuve                                    | files.delete | {}        | interdit      | interdit    | non exécuté   |
      | l'utilisateur approuve                                    | files.read   | [1]       | arguments invalides | aucune | non exécuté   |

  @E2-6
  Scénario: le délai maximum interrompt un outil trop long
    Étant donné l'outil "files.read" dure plus longtemps que le délai maximum
    Quand le modèle appelle "files.read"
    Alors l'appel se termine par "délai dépassé"
    Et le modèle reçoit un message contenant "délai maximum dépassé"

  @E2-6
  Scénario: l'annulation par l'utilisateur interrompt l'outil en cours
    Quand le modèle appelle "files.read" et l'utilisateur annule pendant l'exécution
    Alors l'appel se termine par "annulé"
    Et le journal enregistre l'appel avec la décision "automatique" et l'issue "annulé"

  @E2-6
  Scénario: un résultat non fiable n'est marqué que si l'outil s'est exécuté
    Étant donné une règle "web.*" au niveau "à confirmer"
    Et un outil "web.fetch" en lecture seule dont la sortie est non fiable
    Et l'utilisateur refuse
    Quand le modèle appelle "web.fetch"
    Alors l'appel se termine par "refusé"
    Et le résultat n'est pas marqué non fiable
