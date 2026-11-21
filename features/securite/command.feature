# language: fr
Fonctionnalité: Command et validation des arguments
  Toute exécution d'outil passe par une Command construite par le cœur. Les
  arguments proposés par le modèle sont vérifiés contre le schéma de l'outil
  avant toute autre étape, et revérifiés s'ils sont modifiés par
  l'utilisateur.

  Contexte:
    Étant donné une règle "files.*" au niveau "automatique"
    Et une règle "files.write" au niveau "à confirmer"
    Et un outil "files.read" en lecture seule
    Et l'outil "files.read" attend des arguments conformes au schéma :
      """
      {
        "type": "object",
        "properties": {"path": {"type": "string"}},
        "required": ["path"],
        "additionalProperties": false
      }
      """
    Et un outil "files.write" à effet de bord
    Et l'outil "files.write" attend des arguments conformes au schéma :
      """
      {
        "type": "object",
        "properties": {"path": {"type": "string"}, "content": {"type": "string"}},
        "required": ["path", "content"],
        "additionalProperties": false
      }
      """

  @E2-2
  Scénario: une Command vide refuse de s'exécuter
    Étant donné une Command qui n'a pas été construite par le cœur
    Quand on tente de l'exécuter
    Alors elle refuse de s'exécuter
    Et elle ne peut pas être enregistrée dans le registre

  @E2-2
  Scénario: un outil autorisé s'exécute à travers sa Command
    Quand le modèle appelle "files.read" avec {"path": "notes.md"}
    Alors l'appel se termine par "réussi"
    Et les étapes se déroulent dans l'ordre :
      | exécution de files.read |
      | journal                 |

  @E2-3
  Plan du scénario: des arguments invalides sont rejetés avant toute autre étape
    Quand le modèle appelle "<outil>" avec <arguments>
    Alors l'appel se termine par "arguments invalides"
    Et aucune validation n'est demandée
    Et l'outil "<outil>" n'est pas exécuté
    Et le journal enregistre l'appel avec la décision "aucune" et l'issue "non exécuté"

    Exemples:
      | outil       | arguments                         |
      | files.read  | {}                                |
      | files.read  | {"path": 42}                      |
      | files.read  | {"path": "a", "inattendu": true}  |
      | files.write | {"path": "a"}                     |

  @E2-3
  Scénario: des arguments modifiés par l'utilisateur sont revalidés
    Étant donné l'utilisateur approuve en remplaçant les arguments par {"path": "a.md"}
    Quand le modèle appelle "files.write" avec {"path": "a.md", "content": "x"}
    Alors une validation est demandée à cause de la configuration
    Et l'appel se termine par "arguments invalides"
    Et le modèle reçoit un message contenant "arguments modifiés par l'utilisateur"
    Et l'outil "files.write" n'est pas exécuté

  @E2-3
  Scénario: des arguments modifiés et valides remplacent ceux du modèle
    Étant donné l'utilisateur approuve en remplaçant les arguments par {"path": "b.md", "content": "corrigé"}
    Quand le modèle appelle "files.write" avec {"path": "a.md", "content": "x"}
    Alors l'appel se termine par "réussi"
    Et l'outil "files.write" est exécuté avec {"path": "b.md", "content": "corrigé"}
