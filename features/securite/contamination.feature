# language: fr
Fonctionnalité: Règle de contamination
  Un contenu externe (email, page web, résultat d'un outil non fiable) peut
  contenir une injection de prompt. Dès qu'une conversation en contient, elle
  est contaminée pour de bon : aucun effet de bord ne s'y déclenche plus sans
  confirmation de l'utilisateur.

  Contexte:
    Étant donné une règle "files.*" au niveau "automatique"
    Et une règle "email.*" au niveau "automatique"
    Et un outil "files.read" en lecture seule
    Et un outil "files.write" à effet de bord
    Et un outil "email.read" en lecture seule dont la sortie est non fiable

  @E2-5
  Scénario: un outil à effet de bord automatique redevient « à confirmer »
    Étant donné la conversation est contaminée
    Et l'utilisateur approuve
    Quand le modèle appelle "files.write"
    Alors une validation est demandée à cause de la contamination
    Et la validation propose seulement la portée "une fois"
    Et l'appel se termine par "réussi"

  @E2-5
  Scénario: un outil en lecture seule reste automatique
    Étant donné la conversation est contaminée
    Quand le modèle appelle "files.read"
    Alors aucune validation n'est demandée
    Et l'appel se termine par "réussi"

  @E2-5
  Scénario: sans contamination, la règle de l'utilisateur s'applique
    Quand le modèle appelle "files.write"
    Alors aucune validation n'est demandée
    Et l'appel se termine par "réussi"

  @E2-5
  Scénario: hors contamination, les portées « une fois » et « session » sont proposées
    Étant donné une règle "notes.*" au niveau "à confirmer"
    Et un outil "notes.create" à effet de bord
    Et l'utilisateur approuve
    Quand le modèle appelle "notes.create"
    Alors une validation est demandée à cause de la configuration
    Et la validation propose les portées "une fois" et "session"

  @E2-5
  Scénario: une approbation « pour la session » ne vaut plus une fois la conversation contaminée
    Étant donné une règle "notes.*" au niveau "à confirmer"
    Et un outil "notes.create" à effet de bord
    Et l'utilisateur approuve pour la session
    Et le modèle a déjà appelé "notes.create" une fois
    Quand la conversation est contaminée
    Et le modèle appelle "notes.create"
    Alors 2 validations ont été demandées
    Et la validation propose seulement la portée "une fois"

  @E2-6 @E3-5
  Scénario: la sortie d'un outil non fiable est marquée par la Command
    Quand le modèle appelle "email.read"
    Alors l'appel se termine par "réussi"
    Et le résultat est marqué non fiable

  @E3-5
  Scénario: un résultat non fiable contamine la conversation de façon définitive
    Étant donné l'agent dispose des outils du cœur
    Et l'utilisateur approuve
    Quand l'agent traite un message où le modèle appelle "email.read" puis répond
    Alors la conversation de l'agent est contaminée
    Et le résultat de "email.read" est d'origine externe dans l'historique
    Quand l'agent traite un message où le modèle appelle "files.write" puis répond
    Alors une validation est demandée à cause de la contamination
    Et la conversation de l'agent est contaminée

  @E3-5
  Scénario: une conversation rouverte reste contaminée
    Étant donné l'agent dispose des outils du cœur
    Et une conversation contaminée rouverte depuis le stockage
    Et l'utilisateur approuve
    Quand l'agent traite un message où le modèle appelle "files.write" puis répond
    Alors une validation est demandée à cause de la contamination
