# Backlog V0 – Assistant de bureau

Découpage de la V0 en 12 épics et tickets, destiné à être importé dans un projet GitHub. Convention : identifiant `E<épic>-<ticket>`, un ticket = une tranche livrable et testable.

Hors V0 : registre distant, éditeur de plugins, plugins TypeScript, plugins privilégiés, vues web components des plugins, contenu sensible réservé au local.

## E1 – Socle du projet

- **E1-1 Initialiser le dépôt** : go.mod, arborescence cible, Taskfile, README.
  - Dépend de : —
  - Critères : l'arborescence correspond au document de conception ; `task --list` affiche les tâches de build, test et lint.
- **E1-2 Projet Wails v3** : fenêtre vide et icône dans la barre système.
  - Dépend de : E1-1
  - Critères : `task dev` lance l'application sur macOS, Windows et Linux ; l'icône de la barre système ouvre et ferme la fenêtre.
- **E1-3 Frontend React TypeScript strict**.
  - Dépend de : E1-2
  - Critères : strict, noUncheckedIndexedAccess et exactOptionalPropertyTypes activés ; un `any` explicite ou implicite fait échouer le build.
- **E1-4 Architecture par features imposée**.
  - Dépend de : E1-3
  - Critères : ESLint échoue sur un import entre features, un import profond ou un import de `features` depuis `shared` ; appels aux bindings autorisés uniquement dans les dossiers `api/`.
- **E1-5 Lint et tests Go**.
  - Dépend de : E1-1
  - Critères : golangci-lint configuré ; un import d'un adaptateur depuis `internal/domain` fait échouer le lint.
- **E1-6 CI**.
  - Dépend de : E1-4, E1-5
  - Critères : chaque pull request lance lint, tests et build sur les trois systèmes ; une PR en échec ne peut pas être fusionnée.
- **E1-7 Premiers ADR**.
  - Dépend de : E1-1
  - Critères : cinq ADR dans `docs/adr` (hexagonal, Wails v3, Wasm, MCP plutôt que gRPC, modèle Command), chacun avec contexte, décision et conséquences.

## E2 – Noyau de sécurité

- **E2-1 Ports** : interfaces et types.
  - Dépend de : E1-5
  - Critères : les sept ports et leurs types compilent dans `internal/ports` ; aucun import d'adaptateur ; `Part` et `Event` sont des interfaces fermées.
- **E2-2 Type Command**.
  - Dépend de : E2-1
  - Critères : champs non exportés ; seul le constructeur du cœur crée une Command ; une Command vide refuse de s'exécuter (test).
- **E2-3 Validation des arguments**.
  - Dépend de : E2-2
  - Critères : des arguments invalides sont rejetés avant toute autre étape ; des arguments modifiés par l'utilisateur sont revalidés.
- **E2-4 Politique de validation**.
  - Dépend de : E2-1
  - Critères : règles par outil et par motif ; la règle la plus spécifique l'emporte ; un outil sans règle est « à confirmer » ; un plugin ne peut fixer aucun niveau.
- **E2-5 Règle de contamination**.
  - Dépend de : E2-4
  - Critères : session contaminée + outil à effet de bord → « à confirmer » même si la règle dit automatique ; seule la portée « une fois » est proposée.
- **E2-6 Exécution complète**.
  - Dépend de : E2-2, E2-3, E2-5
  - Critères : les huit étapes s'exécutent dans l'ordre ; refus renvoyé avec la note ; délai dépassé et annulation gérés ; une entrée de journal pour chaque issue ; résultat non fiable marqué par la Command.
- **E2-7 Registre**.
  - Dépend de : E2-6
  - Critères : n'accepte que des `*Command` ; nom en double refusé ; les outils interdits n'apparaissent jamais dans la liste envoyée au modèle.
- **E2-8 Tests de non-contournement**.
  - Dépend de : E2-7
  - Critères : un test parcourt tous les outils enregistrés et vérifie qu'aucun ne s'exécute hors Command ; un outil interdit appelé quand même est refusé.

## E3 – Boucle de l'agent

- **E3-1 Faux LLM scénarisé**.
  - Dépend de : E2-1
  - Critères : un scénario décrit une suite de réponses (texte, appels d'outils, erreurs) ; utilisable dans tous les tests du domaine.
- **E3-2 Boucle de base**.
  - Dépend de : E3-1
  - Critères : un message utilisateur produit une réponse texte ; l'historique contient les deux messages.
- **E3-3 Appels d'outils**.
  - Dépend de : E3-2, E2-7
  - Critères : un ou plusieurs appels par tour exécutés via le registre ; résultats réinjectés ; un refus est renvoyé au modèle sans arrêter la boucle.
- **E3-4 Garde-fous**.
  - Dépend de : E3-3
  - Critères : la boucle s'arrête à la limite de tours avec un message clair ; l'annulation interrompt l'appel LLM et l'outil en cours.
- **E3-5 Provenance et contamination**.
  - Dépend de : E3-3, E2-5
  - Critères : chaque message porte son origine ; un résultat non fiable marque la conversation contaminée de façon définitive.
- **E3-6 Streaming vers l'interface**.
  - Dépend de : E3-2
  - Critères : les événements texte, appel d'outil, validation et fin sont émis vers le front dans l'ordre.
- **E3-7 Résumé des longues conversations**.
  - Dépend de : E3-2, E4-3
  - Critères : au-delà d'un seuil de la limite de contexte, les anciens messages sont résumés ; les récents restent entiers ; l'état contaminé est conservé.

## E4 – Fournisseurs LLM

- **E4-1 Adaptateur Anthropic**.
  - Dépend de : E2-1, E5-2
  - Critères : streaming texte et appels d'outils ; format neutre traduit dans les deux sens ; clé lue via Secrets.
- **E4-2 Adaptateur compatible OpenAI**.
  - Dépend de : E2-1, E5-2
  - Critères : fonctionne avec OpenRouter et avec LM Studio en local, même code, URL configurable.
- **E4-3 Capacités des modèles**.
  - Dépend de : E4-1, E4-2
  - Critères : outils, images et limite de contexte exposés ; un modèle sans outils reçoit une requête sans outils et l'interface le signale.
- **E4-4 Encapsulation du contenu externe**.
  - Dépend de : E4-1, E4-2, E3-5
  - Critères : tout contenu d'origine externe est encapsulé et signalé comme non fiable dans la requête, pour les deux adaptateurs.
- **E4-5 Erreurs et reprises**.
  - Dépend de : E4-1, E4-2
  - Critères : erreurs réseau et limites de débit produisent un événement Failure avec Retryable ; reprise avec délai croissant ; nombre d'essais borné.
- **E4-6 Tests sur réponses enregistrées**.
  - Dépend de : E4-1, E4-2
  - Critères : réponses réelles enregistrées dans `testdata` ; tests rejoués sans réseau en CI.

## E5 – Configuration et secrets

- **E5-1 Chargement YAML**.
  - Dépend de : E2-1
  - Critères : fichier lu dans `os.UserConfigDir` ; fichier invalide → erreur claire et démarrage en mode sûr ; Settings figé après chargement.
- **E5-2 Secrets**.
  - Dépend de : E2-1
  - Critères : lecture et écriture dans le coffre-fort des trois systèmes ; variable d'environnement en secours ; aucune clé en clair dans le fichier ni dans les logs.
- **E5-3 Zones interdites en dur**.
  - Dépend de : E5-1
  - Critères : configuration, plugins, base et journal inaccessibles au module fichiers même s'ils sont dans un dossier autorisé ; liens symboliques et chemins relatifs résolus avant contrôle.
- **E5-4 Détection des modifications externes**.
  - Dépend de : E5-1, E7-9
  - Critères : une modification faite hors de l'application n'est jamais appliquée en silence ; différences affichées au démarrage, appliquées seulement après confirmation.
- **E5-5 Schémas de configuration des modules**.
  - Dépend de : E5-1
  - Critères : chaque module déclare son schéma ; une configuration non conforme désactive le module avec un message clair.

## E6 – Persistance

- **E6-1 Conversations SQLite**.
  - Dépend de : E2-1
  - Critères : sauvegarde et rechargement complets (messages, appels d'outils, résumé) ; une conversation rouverte reste contaminée ; migrations de schéma versionnées.
- **E6-2 Recherche plein texte**.
  - Dépend de : E6-1
  - Critères : recherche dans titres et messages ; résultats triés par pertinence en moins de 200 ms sur 10 000 messages.
- **E6-3 Journal des actions**.
  - Dépend de : E6-1, E2-6
  - Critères : métadonnées seulement par défaut ; contenu complet uniquement en mode débogage ; purge automatique au-delà de la durée de conservation.
- **E6-4 Suivi des tokens et des coûts**.
  - Dépend de : E6-1, E4-1, E4-2
  - Critères : consommation enregistrée par fournisseur et modèle ; coûts calculés depuis la grille configurable ; alerte au dépassement du budget ; modèles locaux à coût nul.

## E7 – Interface de base

- **E7-1 Shell de l'application**.
  - Dépend de : E1-4
  - Critères : barre latérale, zone centrale, panneau droit repliable ; thèmes clair et sombre ; navigation clavier complète.
- **E7-2 Liste des conversations**.
  - Dépend de : E7-1, E6-2
  - Critères : création, ouverture, recherche et épinglage ; la conversation active est mise en évidence.
- **E7-3 Chat**.
  - Dépend de : E7-1, E3-6
  - Critères : texte affiché au fil de l'eau ; bouton d'annulation visible pendant le travail de l'agent et effectif immédiatement.
- **E7-4 Blocs d'appels d'outils**.
  - Dépend de : E7-3
  - Critères : nom, statut (en cours, réussi, refusé, erreur) et durée ; dépliable pour voir arguments et résultat.
- **E7-5 Sélecteur de modèle**.
  - Dépend de : E7-3, E4-3
  - Critères : changement de modèle par conversation ; indicateur local ou distant toujours visible ; consommation affichée.
- **E7-6 Fenêtre de validation**.
  - Dépend de : E7-3, E2-6
  - Critères : action en langage clair, chaîne d'appel, raison ; approuver, refuser avec note, portée « une fois » ou « session » (« une fois » seulement si contaminée) ; sans réponse, aucune exécution.
- **E7-7 Bandeau de contamination**.
  - Dépend de : E7-3, E3-5
  - Critères : apparaît dès la contamination, reste affiché, y compris à la réouverture de la conversation.
- **E7-8 Notifications**.
  - Dépend de : E7-1
  - Critères : port Notifier ; notification native pour une validation en attente en arrière-plan ; centre interne ; clic vers la conversation ; aucun contenu sensible dans la notification système.
- **E7-9 Réglages**.
  - Dépend de : E7-1, E5-1, E5-2
  - Critères : fournisseurs, clés API masquées, permissions, dossiers autorisés, notifications, budget ; seule voie de modification des permissions.
- **E7-10 Formulaires générés**.
  - Dépend de : E7-9, E5-5
  - Critères : un formulaire valide est généré depuis chaque schéma de configuration, avec messages d'erreur par champ.
- **E7-11 Écran de suivi des coûts**.
  - Dépend de : E7-1, E6-4
  - Critères : coûts par conversation, jour, mois et fournisseur ; état de l'alerte de budget.

## E8 – Modules vague 1

- **E8-1 Module fichiers – lecture**.
  - Dépend de : E2-7, E5-3
  - Critères : recherche par nom et contenu, lecture ; tout chemin hors des dossiers autorisés est refusé ; fichiers téléchargés marqués non fiables.
- **E8-2 Module fichiers – écriture**.
  - Dépend de : E8-1
  - Critères : création, déplacement, suppression ; suppression « à confirmer » dans la configuration par défaut ; zones interdites respectées.
- **E8-3 Vue fichiers**.
  - Dépend de : E8-1, E7-6
  - Critères : résultats et aperçu ; la confirmation de suppression liste chaque fichier concerné.
- **E8-4 Module tâches**.
  - Dépend de : E2-7
  - Critères : ajout, liste, modification, fin, suppression ; fichier local lisible à la main ; écritures atomiques.
- **E8-5 Vue tâches**.
  - Dépend de : E8-4, E7-1
  - Critères : cases à cocher, échéances, priorité, ajout rapide ; affichage dans le chat et dans le panneau droit ; synchronisée avec les actions de l'agent.
- **E8-6 Module notes**.
  - Dépend de : E2-7
  - Critères : création, lecture, modification et recherche de notes Markdown stockées localement.
- **E8-7 Vue notes**.
  - Dépend de : E8-6, E7-1
  - Critères : liste et éditeur Markdown ; modifications visibles par l'agent.

## E9 – Modules vague 2

- **E9-1 Port de recherche web et premier adaptateur**.
  - Dépend de : E2-1, E5-2
  - Critères : port indépendant du fournisseur ; adaptateur Brave ou Tavily ; clé lue via Secrets.
- **E9-2 Module recherche web**.
  - Dépend de : E9-1, E2-7
  - Critères : résultats avec titres, extraits et sources ; marqués non fiables, donc contamination de la session.
- **E9-3 Vue recherche web**.
  - Dépend de : E9-2, E7-3
  - Critères : résultats cliquables avec sources.
- **E9-4 Module mémoire**.
  - Dépend de : E2-7, E6-1
  - Critères : memory.save et memory.search ; souvenirs consultables et supprimables par l'utilisateur.

## E10 – Module emails

- **E10-1 Port email et adaptateur IMAP en lecture**.
  - Dépend de : E2-1, E5-2
  - Critères : connexion IMAP sécurisée (TLS) ; liste et lecture des messages ; port indépendant du protocole.
- **E10-2 Outils de lecture et recherche**.
  - Dépend de : E10-1, E2-7
  - Critères : email.list, email.read, email.search ; contenu marqué non fiable, donc contamination de la session.
- **E10-3 Envoi SMTP**.
  - Dépend de : E10-1, E2-6
  - Critères : email.send « à confirmer » par défaut ; envoi uniquement après validation ; résultat journalisé.
- **E10-4 Vue boîte de réception et lecture**.
  - Dépend de : E10-2, E7-1
  - Critères : liste des messages, lecture d'un email ; contenu HTML affiché sans exécution de script ni chargement distant par défaut.
- **E10-5 Vue brouillon éditable**.
  - Dépend de : E10-3, E7-6
  - Critères : destinataires, objet et corps modifiables dans la fenêtre de validation ; c'est la version modifiée qui part, après revalidation.
- **E10-6 Configuration des comptes**.
  - Dépend de : E10-1, E7-10
  - Critères : ajout d'un compte depuis les réglages ; identifiants uniquement dans le coffre-fort du système ; test de connexion.

## E11 – Hôte de plugins Wasm

- **E11-1 Hôte wazero**.
  - Dépend de : E2-7
  - Critères : chargement et compilation d'un module Wasm ; aucun accès fichiers ni réseau par défaut (test) ; limites de mémoire et de temps.
- **E11-2 Fonctions de l'hôte**.
  - Dépend de : E11-1, E11-3
  - Critères : appels de modules via leur Command ; seules les fonctions déclarées dans le manifeste et acceptées sont fournies ; chaîne d'appel transmise à la validation et au journal.
- **E11-3 Manifeste et format d'archive**.
  - Dépend de : E2-1
  - Critères : plugin.yaml validé (identifiant, version, capacités, outils de modules, domaines) ; archive invalide refusée avec un message clair.
- **E11-4 Signature**.
  - Dépend de : E11-3, E5-2
  - Critères : clé locale générée et stockée dans le coffre-fort ; signature vérifiée à chaque chargement ; avertissement pour un auteur inconnu ; liste d'auteurs de confiance révocable.
- **E11-5 Installation locale**.
  - Dépend de : E11-4, E7-9
  - Critères : installation depuis une archive ; écran d'acceptation des permissions ; nouvelles capacités à la mise à jour → nouvel accord ; préfixe des outils appliqué.
- **E11-6 Cycle de vie**.
  - Dépend de : E11-2
  - Critères : démarrage des plugins activés ; relance avec délai croissant ; après trois échecs, état « en échec », outils retirés, notification ; arrêt propre.
- **E11-7 SDK Go**.
  - Dépend de : E11-2, E11-3
  - Critères : un plugin s'écrit en quelques lignes ; clients typés générés depuis les schémas des modules ; documentation de prise en main.
- **E11-8 Plugin d'exemple et tests d'intégration**.
  - Dépend de : E11-7, E11-5, E11-6
  - Critères : plugin d'exemple installé, appelé, refusé, planté et relancé dans les tests ; tentative d'accès hors capacités échouée.

## E12 – Distribution

- **E12-1 Signature macOS**.
  - Dépend de : E12-4
  - Critères : application signée Developer ID et notarisée ; ouverture sans avertissement Gatekeeper.
- **E12-2 Signature Windows**.
  - Dépend de : E12-4
  - Critères : exécutable et installeur signés ; pas d'avertissement SmartScreen bloquant.
- **E12-3 Paquets Linux**.
  - Dépend de : E12-4
  - Critères : AppImage et/ou .deb fonctionnels sur une distribution de référence.
- **E12-4 Builds de release en CI**.
  - Dépend de : E1-6
  - Critères : un tag de version produit les artefacts des trois systèmes ; secrets de signature stockés dans la CI uniquement.
- **E12-5 Mises à jour automatiques**.
  - Dépend de : E12-1, E12-2, E12-3
  - Critères : manifeste signé consulté ; signature vérifiée avant remplacement ; mise à jour appliquée avec l'accord de l'utilisateur ; échec sans casser l'installation existante.
