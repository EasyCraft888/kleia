# language: fr
Fonctionnalité: Conversations enregistrées dans SQLite
  Les conversations sont enregistrées dans une base SQLite locale, avec leurs
  messages, leurs appels d'outils, leur résumé et leur état contaminé.

  @E6-1
  Scénario: une conversation est rechargée à l'identique
    Étant donné une conversation "Relances" avec un appel à l'outil "email.read" et un résumé
    Quand la conversation est enregistrée puis l'application redémarre
    Alors la conversation rechargée est identique à celle enregistrée

  @E6-1
  Scénario: une conversation rouverte reste contaminée
    Étant donné une conversation "Relances" contaminée par un résultat non fiable
    Quand la conversation est enregistrée puis l'application redémarre
    Alors la conversation rechargée est contaminée

  @E6-1
  Scénario: le schéma de la base est versionné
    Quand la base est créée
    Alors chaque migration du schéma est enregistrée avec son numéro de version
    Et rouvrir la base ne rejoue aucune migration
