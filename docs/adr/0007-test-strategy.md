# 0007 – Stratégie de tests et scénarios Gherkin

- Statut : acceptée
- Date : 2026-11-21

## Contexte

Chaque ticket du backlog livre ses tests unitaires : `go test` côté Go,
Vitest côté frontend. Ils couvrent bien les cas limites, mais ils sont écrits
pour des développeurs : on ne retrouve pas facilement, en les lisant, les
critères d'acceptation des tickets ni les règles des spécifications
fonctionnelles (validation, contamination, zones interdites…).

Les règles de sécurité sont le cœur du produit. Elles doivent rester lisibles
et vérifiées à chaque modification, sans dépendre du réseau, d'un vrai
fournisseur de modèle ni du coffre-fort du système, qui n'est pas disponible
sur les machines de CI.

## Décision

Deux niveaux de tests, lancés par les mêmes commandes (`task test`, CI sur
les trois systèmes) :

- **tests unitaires**, à côté du code : `_test.go` et `*.test.ts(x)`. Ils
  couvrent les cas limites et les détails d'implémentation ;
- **scénarios d'acceptation** en Gherkin, écrits en français
  (`# language: fr`). Ils décrivent le comportement visible, critère par
  critère :
  - côté Go, avec [godog](https://github.com/cucumber/godog). Les fichiers
    `.feature` sont dans `features/`, rangés par domaine. Les étapes sont dans
    `internal/acceptance`, qui se lance avec `go test ./...` ;
  - côté frontend, avec
    [vitest-cucumber](https://github.com/amiceli/vitest-cucumber). Les
    fichiers `.feature` sont rangés à côté des composants, et les composants
    sont rendus avec Testing Library dans jsdom.

Règles des scénarios :

- chaque scénario porte le tag du ticket dont il vérifie un critère
  (`@E2-5`), ce qui permet de lancer un ticket seul :
  `go test ./internal/acceptance/ -godog.tags=@E2-5` ;
- les étapes pilotent le cœur par les ports et réutilisent les doublures
  existantes (`commandtest`, `llmtest`, réponses enregistrées). Un adaptateur
  réel n'est utilisé que si la fonctionnalité porte sur l'adaptateur
  lui-même ;
- jamais de réseau ni de coffre-fort du système en CI. Les scénarios qui en
  ont besoin portent le tag `@coffre-systeme` ou `@reseau`, exclus par
  défaut. Le tag `@wip` désigne un scénario en attente d'un ticket non livré ;
- la suite est stricte : une étape non définie fait échouer les tests ;
- à partir de l'épic E6, un ticket n'est terminé que si ses critères
  d'acceptation sont décrits par des scénarios.

## Conséquences

- Les critères des tickets et les règles de sécurité se lisent dans
  `features/`, en français, et restent vérifiés à chaque pull request.
- Un scénario et un test unitaire peuvent se recouvrir. On l'accepte, à
  condition que le scénario reste au niveau du comportement : le détail
  reste dans les tests unitaires.
- Les étapes Go dépendent des API du cœur. Une évolution de ces API touche
  aussi `internal/acceptance`.
- Contrepartie : une dépendance de test de plus de chaque côté (godog,
  vitest-cucumber) et un vocabulaire d'étapes à entretenir.
