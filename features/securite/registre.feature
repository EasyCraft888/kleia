# language: fr
Fonctionnalité: Registre des outils
  Le registre n'accepte que des Command construites par le cœur. Il présente
  au modèle les outils autorisés et fait passer chaque appel par la Command
  de l'outil.

  Contexte:
    Étant donné les règles suivantes :
      | motif        | niveau      |
      | files.*      | automatique |
      | files.delete | à confirmer |
      | email.send   | interdit    |
      | email.read   | automatique |
    Et un outil "files.read" en lecture seule
    Et un outil "files.delete" à effet de bord
    Et un outil "email.send" à effet de bord
    Et un outil "email.read" en lecture seule dont la sortie est non fiable
    Et un outil "notes.create" à effet de bord

  @E2-7
  Scénario: un nom d'outil déjà enregistré est refusé
    Alors l'enregistrement d'un second outil "files.read" est refusé

  @E2-7
  Scénario: les outils interdits ne sont jamais proposés au modèle
    Alors les outils proposés au modèle sont "email.read, files.delete, files.read, notes.create"

  @E2-7 @E2-8
  Scénario: un outil interdit appelé quand même est refusé
    Quand le modèle appelle "email.send" avec {"to": "a@exemple.fr"}
    Alors l'appel se termine par "interdit"
    Et aucune validation n'est demandée
    Et l'outil "email.send" n'est pas exécuté
    Et le journal enregistre l'appel avec la décision "interdit" et l'issue "non exécuté"

  @E2-7
  Scénario: un outil inconnu est signalé au modèle
    Quand le modèle appelle "files.rename"
    Alors l'appel se termine par "outil inconnu"

  @E2-8
  Plan du scénario: aucun outil enregistré ne s'exécute hors de sa Command
    Étant donné <état>
    Et l'utilisateur approuve
    Alors chaque outil enregistré suit le déroulé de sa Command

    Exemples:
      | état                                                 |
      | une configuration chargée                            |
      | la conversation est contaminée                       |
