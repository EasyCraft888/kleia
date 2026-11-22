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
| [0005](0005-modele-command.md) | Modèle Command pour l'exécution des outils | Acceptée (amended by 0014, 0018) |
| [0006](0006-documentation-utilisateur-embarquee.md) | Documentation utilisateur embarquée et rendu Markdown | Acceptée |
| [0007](0007-strategie-de-tests.md) | Stratégie de tests et scénarios Gherkin | Acceptée (langue remplacée par 0008) |
| [0008](0008-english-repository-language.md) | English as the repository language | Accepted |
| [0009](0009-generated-forms-json-schema.md) | Generated forms from JSON Schema | Accepted |
| [0010](0010-i18n-library.md) | i18next for the interface translations | Accepted |
| [0011](0011-imap-library.md) | go-imap v2 for the IMAP adapter | Accepted (amended by 0017) |
| [0012](0012-module-accounts.md) | Module accounts | Accepted |
| [0013](0013-smtp-library.md) | go-smtp for the SMTP adapter | Accepted (amended by 0017) |
| [0014](0014-tool-preparation.md) | Tool preparation before approval | Accepted (amended by 0019) |
| [0015](0015-untrusted-email-html.md) | Rendering untrusted email HTML | Accepted |
| [0016](0016-edited-arguments-reported-to-the-model.md) | Edited arguments are reported to the model | Accepted (amended by 0019) |
| [0017](0017-sent-copy.md) | Copy of sent mail to the Sent folder | Accepted |
| [0018](0018-tool-warnings-in-the-journal.md) | Tool warnings in the journal | Accepted |
| [0019](0019-reply-threading.md) | Replies: one bounded read before approval | Accepted |
| [0020](0020-oauth-sign-in-for-mail-providers.md) | OAuth 2.0 sign-in for mail providers | Accepted |
| [0021](0021-account-connection-in-settings.md) | Connecting an account in the settings | Accepted |
| [0022](0022-mail-app-automation.md) | Installed mail apps through their automation interface | Accepted |

Pour ajouter une décision, copier une fiche existante avec le numéro suivant.
