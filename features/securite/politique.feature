# language: fr
Fonctionnalité: Politique de validation
  Seul l'utilisateur fixe, dans sa configuration, le niveau de validation de
  chaque outil : automatique, à confirmer ou interdit. Une règle vise un outil
  précis ou un motif ; la plus spécifique l'emporte.

  @E2-4
  Plan du scénario: la règle la plus spécifique l'emporte
    Étant donné les règles suivantes :
      | motif             | niveau      |
      | *                 | interdit    |
      | files.*           | automatique |
      | files.delete      | à confirmer |
      | docker.images.*   | automatique |
      | docker.*          | à confirmer |
    Alors le niveau de "<outil>" est "<niveau>", fixé par la règle "<règle>"

    Exemples:
      | outil                | niveau      | règle           |
      | files.read           | automatique | files.*         |
      | files.delete         | à confirmer | files.delete    |
      | docker.images.list   | automatique | docker.images.* |
      | docker.prune         | à confirmer | docker.*        |
      | email.send           | interdit    | *               |

  @E2-4
  Scénario: un outil sans règle est « à confirmer »
    Étant donné une configuration sans aucune règle
    Alors le niveau de "notes.create" est "à confirmer", sans règle appliquée

  @E2-4
  Scénario: un outil sans règle demande une validation avant de s'exécuter
    Étant donné une configuration sans aucune règle
    Et un outil "notes.create" à effet de bord
    Et l'utilisateur approuve
    Quand le modèle appelle "notes.create"
    Alors une validation est demandée à cause de la configuration
    Et les étapes se déroulent dans l'ordre :
      | validation                |
      | exécution de notes.create |
      | journal                   |

  @E2-4
  Scénario: un plugin ne peut fixer aucun niveau
    Alors le contrat d'un outil ne permet pas de déclarer un niveau de validation

  @E2-4
  Scénario: un outil de plugin suit la règle de l'utilisateur
    Étant donné une règle "docker.*" au niveau "à confirmer"
    Et un outil "docker.prune" à effet de bord
    Et l'utilisateur refuse avec la note "pas maintenant"
    Quand le modèle appelle "docker.prune"
    Alors une validation est demandée à cause de la configuration
    Et l'appel se termine par "refusé"
    Et le modèle reçoit un message contenant "pas maintenant"
    Et l'outil "docker.prune" n'est pas exécuté
