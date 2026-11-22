# Décisions d'architecture (ADR)

Une fiche par décision : contexte, décision, conséquences. Une décision
acceptée n'est pas réécrite : on la remplace par une nouvelle fiche qui la
déclare « remplacée ».

| N° | Décision | Statut |
| --- | --- | --- |
| [0001](0001-architecture-hexagonale.md) | Architecture hexagonale | Acceptée |
| [0002](0002-wails-v3.md) | Wails v3 pour l'application de bureau | Acceptée |
| [0003](0003-plugins-wasm.md) | WebAssembly comme format par défaut des plugins | Acceptée |
| [0004](0004-mcp-plutot-que-grpc.md) | MCP plutôt que gRPC pour le protocole des plugins | Acceptée |
| [0005](0005-modele-command.md) | Modèle Command pour l'exécution des outils | Acceptée |
| [0006](0006-documentation-utilisateur-embarquee.md) | Documentation utilisateur embarquée et rendu Markdown | Acceptée |
| [0007](0007-strategie-de-tests.md) | Stratégie de tests et scénarios Gherkin | Acceptée (langue remplacée par 0008) |
| [0008](0008-english-repository-language.md) | English as the repository language | Accepted |
| [0009](0009-generated-forms-json-schema.md) | Generated forms from JSON Schema | Accepted |
| [0010](0010-i18n-library.md) | i18next for the interface translations | Accepted |
| [0011](0011-structured-tool-results.md) | Structured tool results for views | Accepted |
| [0012](0012-handler-raises-untrusted-mark.md) | A handler can raise the untrusted mark, never lower it | Accepted (supplements 0005) |
| [0013](0013-mcp-client.md) | MCP client: the official Go SDK, and MCP tools are never trusted | Accepted (supplements 0004) |
| [0014](0014-local-semantic-search.md) | Local semantic search: sqlite-vec, an Embedder port and an embedded llama-server | Accepted |
| [0017](0017-skills.md) | Skills: Agent Skills folders, instructions only | Accepted |

Pour ajouter une décision, copier une fiche existante avec le numéro suivant.
