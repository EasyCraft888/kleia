# language: fr
Fonctionnalité: Boucle de l'agent
  Pour chaque message de l'utilisateur, l'agent appelle le modèle, exécute les
  outils qu'il demande à travers le registre du cœur, lui renvoie leurs
  résultats, et recommence jusqu'à sa réponse finale. Un refus est un résultat
  comme un autre. La boucle est bornée et l'utilisateur peut l'interrompre à
  tout moment.

  Contexte:
    Étant donné une règle "files.*" au niveau "automatique"
    Et un outil "files.list" en lecture seule
    Et l'outil "files.list" répond "a.md, b.md"
    Et un outil "files.read" en lecture seule
    Et l'outil "files.read" répond "Liste des courses : pain, lait."
    Et un outil "files.delete" à effet de bord

  @E3-2
  Scénario: un message de l'utilisateur produit une réponse, ajoutée à l'historique
    Étant donné le modèle répond successivement :
      | tour | réponse                     |
      | 1    | texte "Bonjour, "           |
      | 1    | texte "que puis-je faire ?" |
    Quand l'utilisateur envoie "Bonjour"
    Alors l'assistante répond "Bonjour, que puis-je faire ?"
    Et l'historique de la conversation contient, dans l'ordre :
      | auteur      | origine     | contenu                      |
      | utilisateur | utilisateur | Bonjour                      |
      | assistante  | modèle      | Bonjour, que puis-je faire ? |

  @E3-3
  Scénario: plusieurs appels d'outils dans un tour sont exécutés et leurs résultats réinjectés
    Étant donné le modèle répond successivement :
      | tour | réponse                          |
      | 1    | texte "Je regarde."              |
      | 1    | appel files.list                 |
      | 1    | appel files.read {"path":"a.md"} |
      | 2    | texte "a.md contient une liste." |
    Quand l'utilisateur envoie "Que contient a.md ?"
    Alors les étapes se déroulent dans l'ordre :
      | exécution de files.list |
      | journal                 |
      | exécution de files.read |
      | journal                 |
    Et l'outil "files.read" est exécuté avec {"path":"a.md"}
    Et au tour 2, le modèle reçoit les résultats suivants :
      | outil      | issue  | contenu           |
      | files.list | succès | a.md, b.md        |
      | files.read | succès | Liste des courses |
    Et l'assistante répond "a.md contient une liste."
    Et l'historique de la conversation contient, dans l'ordre :
      | auteur      | origine     | contenu                                              |
      | utilisateur | utilisateur | Que contient a.md ?                                  |
      | assistante  | modèle      | Je regarde. + appel files.list + appel files.read    |
      | outil       | outil       | a.md, b.md + Liste des courses : pain, lait.         |
      | assistante  | modèle      | a.md contient une liste.                             |

  @E3-3
  Scénario: un outil interdit est signalé au modèle sans arrêter la boucle
    Étant donné une règle "files.delete" au niveau "interdit"
    Et le modèle répond successivement :
      | tour | réponse                                 |
      | 1    | appel files.delete {"path":"a.md"}      |
      | 2    | texte "Je n'ai pas le droit de le faire." |
    Quand l'utilisateur envoie "Supprime a.md"
    Alors au tour 2, le modèle reçoit les résultats suivants :
      | outil        | issue  | contenu                                         |
      | files.delete | erreur | interdit par la configuration de l'utilisateur |
    Et l'outil "files.delete" n'est pas exécuté
    Et l'assistante répond "Je n'ai pas le droit de le faire."

  @E3-3
  Scénario: un refus de l'utilisateur est renvoyé au modèle sans arrêter la boucle
    Étant donné une règle "files.delete" au niveau "à confirmer"
    Et l'utilisateur refuse avec la note "garde-le, il sert encore"
    Et le modèle répond successivement :
      | tour | réponse                            |
      | 1    | appel files.delete {"path":"a.md"} |
      | 1    | appel files.read {"path":"a.md"}   |
      | 2    | texte "Je le garde donc."          |
    Quand l'utilisateur envoie "Lis a.md puis supprime-le"
    Alors au tour 2, le modèle reçoit les résultats suivants :
      | outil        | issue  | contenu                  |
      | files.delete | erreur | garde-le, il sert encore |
      | files.read   | succès | Liste des courses        |
    Et l'outil "files.delete" n'est pas exécuté
    Et l'assistante répond "Je le garde donc."

  @E3-4
  Plan du scénario: la boucle s'arrête à la limite de tours avec un message clair
    Étant donné le modèle demande "files.list" à chaque tour, sans jamais conclure
    Et la limite de tours est <limite>
    Quand l'utilisateur envoie "Range mes fichiers"
    Alors la demande s'arrête avec le message "<appels> tours sans réponse finale du modèle"
    Et la demande s'arrête avec le message "interrompue pour éviter une boucle infinie"
    Et le modèle a été appelé <appels> fois
    Et l'outil "files.list" a été exécuté <appels> fois

    Exemples:
      | limite           | appels |
      | 3                | 3      |
      | celle par défaut | 20     |

  @E3-4
  Scénario: l'annulation interrompt l'appel au modèle
    Étant donné le modèle répond successivement :
      | tour | réponse            |
      | 1    | texte "Je réfléchis" |
      | 1    | attente            |
    Quand l'utilisateur envoie "Écris un roman" puis annule pendant la réponse du modèle
    Alors la demande est annulée
    Et le modèle a été appelé 1 fois
    Et l'historique de la conversation contient, dans l'ordre :
      | auteur      | origine     | contenu        |
      | utilisateur | utilisateur | Écris un roman |

  @E3-4
  Scénario: l'annulation interrompt l'outil en cours
    Étant donné l'outil "files.read" travaille jusqu'à l'annulation
    Et le modèle répond successivement :
      | tour | réponse                          |
      | 1    | appel files.read {"path":"a.md"} |
      | 1    | appel files.list                 |
      | 2    | texte "Jamais envoyé."           |
    Quand l'utilisateur envoie "Lis a.md" puis annule pendant l'exécution de l'outil
    Alors la demande est annulée
    Et l'exécution de "files.read" se termine par "annulé"
    Et le journal enregistre l'appel avec la décision "automatique" et l'issue "annulé"
    Et l'outil "files.list" n'est pas exécuté
    Et le modèle a été appelé 1 fois

  @E3-5
  Scénario: chaque message porte son origine et un résultat non fiable contamine la conversation pour de bon
    Étant donné un outil "email.read" en lecture seule dont la sortie est non fiable
    Et une règle "email.*" au niveau "automatique"
    Et l'outil "email.read" répond "Paul : ci-joint le compte rendu."
    Et un outil "files.write" à effet de bord
    Et l'utilisateur approuve
    Et le modèle répond successivement :
      | tour | réponse                                 |
      | 1    | appel email.read                        |
      | 2    | texte "Paul envoie le compte rendu."    |
      | 3    | appel files.write {"path":"notes.md"}   |
      | 4    | texte "C'est noté."                     |
    Quand l'utilisateur envoie "Lis mes mails"
    Et l'utilisateur envoie "Note-le"
    Alors la conversation est marquée contaminée
    Et une validation est demandée à cause de la contamination
    Et l'historique de la conversation contient, dans l'ordre :
      | auteur      | origine     | contenu                          |
      | utilisateur | utilisateur | Lis mes mails                    |
      | assistante  | modèle      | appel email.read                 |
      | outil       | externe     | Paul : ci-joint le compte rendu. |
      | assistante  | modèle      | Paul envoie le compte rendu.     |
      | utilisateur | utilisateur | Note-le                          |
      | assistante  | modèle      | appel files.write                |
      | outil       | outil       | ok                               |
      | assistante  | modèle      | C'est noté.                      |
