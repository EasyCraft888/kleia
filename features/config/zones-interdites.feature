# language: fr
Fonctionnalité: Zones interdites au module fichiers
  La configuration, les plugins, la base et le journal de l'application sont
  des zones protégées, codées dans le cœur : le module fichiers n'y accède
  jamais, même quand l'utilisateur a autorisé un dossier qui les contient.
  Les chemins relatifs, « .. » et les liens symboliques sont résolus avant le
  contrôle.

  Contexte:
    Étant donné un dossier autorisé par l'utilisateur qui contient les dossiers de l'application

  @E5-3
  Plan du scénario: la zone « <zone> » reste inaccessible par un <forme>
    Quand le module fichiers vise la zone "<zone>" par un <forme>
    Alors l'accès est refusé en lecture comme en écriture, car la zone est protégée

    Exemples:
      | zone          | forme           |
      | configuration | chemin absolu   |
      | configuration | chemin relatif  |
      | configuration | lien symbolique |
      | plugins       | chemin absolu   |
      | plugins       | chemin relatif  |
      | plugins       | lien symbolique |
      | base          | chemin absolu   |
      | base          | chemin relatif  |
      | base          | lien symbolique |
      | journal       | chemin absolu   |
      | journal       | chemin relatif  |
      | journal       | lien symbolique |

    @E16-2
    Exemples: the knowledge index and the embedding models
      | zone            | forme           |
      | knowledge index | chemin absolu   |
      | knowledge index | chemin relatif  |
      | knowledge index | lien symbolique |
      | models          | chemin absolu   |
      | models          | chemin relatif  |
      | models          | lien symbolique |

  @E5-3
  Plan du scénario: un document ordinaire du dossier autorisé reste accessible par un <forme>
    Quand le module fichiers vise un document ordinaire par un <forme>
    Alors l'accès est accordé en lecture comme en écriture

    Exemples:
      | forme           |
      | chemin absolu   |
      | chemin relatif  |
      | lien symbolique |
