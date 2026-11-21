# language: fr
Fonctionnalité: Modifications externes de la configuration
  Le fichier de configuration peut être modifié hors de l'application, par
  l'utilisateur ou par un autre programme. Une telle modification n'est
  jamais appliquée en silence : la version approuvée reste en vigueur, et les
  différences sont présentées à l'utilisateur, qui décide.

  Contexte:
    Étant donné un fichier de configuration approuvé contenant :
      """yaml
      version: 1
      permissions:
        - pattern: files.delete
          level: confirm
      """

  @E5-4
  Scénario: une modification pendant que l'application tourne est détectée sans être appliquée
    Étant donné l'application surveille la configuration
    Quand un autre programme remplace "level: confirm" par "level: auto" dans le fichier de configuration
    Alors la modification est signalée comme externe
    Et les différences montrent la ligne retirée "level: confirm" et la ligne ajoutée "level: auto"
    Et la configuration en vigueur règle toujours "files.delete" à "à confirmer"

  @E5-4
  Scénario: une modification faite application fermée est détectée au démarrage sans être appliquée
    Quand un autre programme remplace "level: confirm" par "level: auto" dans le fichier de configuration
    Et l'application charge la configuration
    Alors la modification est signalée comme externe
    Et les différences montrent la ligne retirée "level: confirm" et la ligne ajoutée "level: auto"
    Et la configuration en vigueur règle toujours "files.delete" à "à confirmer"

  @E5-4
  Scénario: une modification externe invalide est signalée avec ses problèmes
    Étant donné l'application surveille la configuration
    Quand un autre programme remplace "level: confirm" par "level: toujours" dans le fichier de configuration
    Alors la modification est signalée comme externe
    Et la modification ne peut pas être appliquée car "niveau invalide"
    Et la configuration en vigueur règle toujours "files.delete" à "à confirmer"

  # La fenêtre de confirmation arrive avec E7-9.
  @E5-4 @wip
  Scénario: l'utilisateur accepte la modification dans la fenêtre de confirmation
    Étant donné l'application surveille la configuration
    Quand un autre programme remplace "level: confirm" par "level: auto" dans le fichier de configuration
    Alors une fenêtre de confirmation présente les différences
    Quand l'utilisateur accepte la modification dans la fenêtre de confirmation
    Alors la configuration en vigueur règle "files.delete" à "automatique"

  @E5-4 @wip
  Scénario: l'utilisateur rejette la modification dans la fenêtre de confirmation
    Étant donné l'application surveille la configuration
    Quand un autre programme remplace "level: confirm" par "level: auto" dans le fichier de configuration
    Alors une fenêtre de confirmation présente les différences
    Quand l'utilisateur rejette la modification dans la fenêtre de confirmation
    Alors le fichier de configuration reprend la version approuvée
    Et la configuration en vigueur règle toujours "files.delete" à "à confirmer"
