# 0001 – Architecture hexagonale

- Statut : acceptée
- Date : 2026-11-21

## Contexte

L'assistant doit parler à plusieurs fournisseurs de modèles (Anthropic,
OpenRouter, LM Studio en local), stocker ses données localement (SQLite,
coffre-fort du système, YAML), exposer une interface de bureau et accueillir
des plugins. Chacun de ces éléments évoluera ou sera remplacé indépendamment.

Le cœur de valeur et de risque est ailleurs : la boucle de l'agent, la
politique de validation et la règle de contamination. Ce code doit pouvoir
être testé sans réseau, sans interface et sans base, avec un faux LLM
scénarisé, et rester lisible pour un audit de sécurité.

## Décision

Le backend suit une architecture hexagonale (ports et adaptateurs) :

- `internal/domain` contient la boucle de l'agent, les conversations, la
  politique de validation et les résumés. Il n'importe que `internal/ports`.
- `internal/ports` déclare les interfaces : LLM, Approver, ConversationStore,
  Journal, Secrets, Config, Notifier. Il n'importe aucune implémentation.
- `internal/adapters` et `internal/modules` implémentent les ports (Wails,
  SQLite, keyring, YAML, wazero, fournisseurs LLM…).
- `cmd/assistant` est la seule racine de composition : il instancie les
  adaptateurs et les injecte dans le domaine.
- `internal/command` et `internal/registry` forment un noyau de sécurité
  séparé, qui ne dépend lui aussi que des ports.

Ces frontières sont vérifiées par l'outillage (depguard dans
`.golangci.yml`), pas seulement par convention. Le frontend applique le même
principe avec ses features (règle ESLint `kleia/feature-boundaries`).

## Conséquences

- Le domaine se teste entièrement avec des doublures des ports ; les
  adaptateurs ont leurs propres tests d'intégration (base temporaire,
  réponses LLM enregistrées, faux serveurs IMAP/SMTP).
- Ajouter un fournisseur LLM ou un stockage revient à écrire un adaptateur,
  sans toucher au domaine.
- L'interface Wails n'est qu'un adaptateur parmi d'autres : une autre
  interface (CLI, serveur) reste possible.
- Coût : davantage d'interfaces et de types de traduction entre le format
  neutre du domaine et celui de chaque adaptateur.
- Un import interdit fait échouer le lint, donc la CI.
