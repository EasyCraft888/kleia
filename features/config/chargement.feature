# language: fr
Fonctionnalité: Chargement de la configuration
  La configuration est un fichier YAML rangé dans le dossier de configuration
  de l'utilisateur. Un fichier invalide n'empêche pas de démarrer :
  l'application explique chaque problème et démarre en mode sûr, où rien
  n'est activé et tout est à confirmer. Une fois chargée, la configuration
  est figée. Chaque module vérifie sa propre configuration avec son schéma.

  @E5-1
  Scénario: un fichier invalide fait démarrer en mode sûr avec une erreur claire
    Étant donné un fichier de configuration contenant :
      """yaml
      version: 1
      allowed_folders:
        - Documents
      permissions:
        - pattern: "files.*"
          level: toujours
      """
    Quand l'application charge la configuration
    Alors le chargement signale une configuration invalide qui mentionne "permissions[0]"
    Et le message mentionne "niveau invalide"
    Et l'application démarre en mode sûr

  @E5-1
  Scénario: une erreur de syntaxe est expliquée
    Étant donné un fichier de configuration contenant :
      """yaml
      version: 1
      permissions: [
      """
    Quand l'application charge la configuration
    Alors le chargement signale une configuration invalide qui mentionne "syntaxe"
    Et l'application démarre en mode sûr

  @E5-1
  Scénario: une clé inconnue est signalée
    Étant donné un fichier de configuration contenant :
      """yaml
      version: 1
      dossiers_autorises:
        - Documents
      """
    Quand l'application charge la configuration
    Alors le chargement signale une configuration invalide qui mentionne "dossiers_autorises"
    Et l'application démarre en mode sûr

  @E5-1
  Scénario: la configuration chargée est figée
    Étant donné un fichier de configuration approuvé contenant :
      """yaml
      version: 1
      allowed_folders:
        - Documents
      permissions:
        - pattern: files.delete
          level: confirm
      modules:
        files:
          enabled: true
          config:
            max_size_mb: 10
      notifications:
        sources:
          email: true
      """
    Quand l'application charge la configuration
    Et un composant modifie la copie de la configuration qu'il a reçue
    Alors la configuration en vigueur est toujours celle du fichier approuvé
    Et un nouveau chargement donne toujours celle du fichier approuvé

  @E5-5
  Plan du scénario: un module dont la configuration n'est pas conforme est désactivé
    Étant donné le module "files" dont la configuration suit le schéma :
      """json
      {
        "type": "object",
        "properties": {
          "max_size_mb": {"type": "integer", "minimum": 1}
        },
        "additionalProperties": false
      }
      """
    Et le module "notes" sans configuration particulière
    Et un fichier de configuration approuvé contenant :
      """yaml
      version: 1
      modules:
        files:
          config: <configuration>
      """
    Quand l'application charge la configuration
    Alors le module "files" est désactivé avec un message qui mentionne "modules.files.config"
    Et le message mentionne "<champ>"
    Et le module "notes" est actif

    Exemples:
      | configuration      | champ        |
      | {max_size_mb: dix} | /max_size_mb |
      | {max_size_mb: 0}   | /max_size_mb |
      | {taille_max: 10}   | taille_max   |

  @E5-5
  Scénario: un module dont la configuration est conforme reste actif
    Étant donné le module "files" dont la configuration suit le schéma :
      """json
      {
        "type": "object",
        "properties": {
          "max_size_mb": {"type": "integer", "minimum": 1}
        },
        "additionalProperties": false
      }
      """
    Et un fichier de configuration approuvé contenant :
      """yaml
      version: 1
      modules:
        files:
          config:
            max_size_mb: 50
      """
    Quand l'application charge la configuration
    Alors le module "files" est actif
