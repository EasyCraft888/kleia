# Assistant de bureau – Spécifications fonctionnelles

## Vision

Application de bureau jouant le rôle d'assistante de direction : prise de notes, gestion des tâches, emails, fichiers, recherche web et interfaces générées à la volée. Elle doit pouvoir se connecter à plusieurs modèles d'IA : Claude (Anthropic), OpenRouter, LM Studio (local).

## Choix techniques

- **Framework** : Wails v3 (Go + frontend web, WebView natif). Version 3.0.0 stable sortie le 26 octobre 2026, 3.1.0 le 1er novembre 2026. Multi-fenêtres, barre système, menus natifs, services.
- **Backend** : Go.
- **Frontend** : React en TypeScript, configuration la plus stricte possible (strict, noUncheckedIndexedAccess, exactOptionalPropertyTypes, aucun any), types générés depuis les bindings Wails.
- **Architecture** : hexagonale (ports et adaptateurs), obligatoire.

## Architecture hexagonale

- **Domaine** : boucle de l'agent (envoi du contexte et des outils au modèle, réception des demandes d'appel d'outil, exécution, renvoi des résultats), politique de validation, journal.
- **Port LLM** : un adaptateur Anthropic, un adaptateur compatible OpenAI (OpenRouter et LM Studio).
- **Port Outils** : registre interne des outils (nom, description, schéma JSON, niveau de risque).
- **Adaptateur client MCP** : pour brancher des serveurs MCP externes.
- **Adaptateur UI** : Wails, un adaptateur parmi d'autres.

### Principe des outils locaux avec un modèle distant

Le modèle distant n'exécute rien. Il reçoit la liste des outils et répond par une demande d'appel (nom + arguments). Le backend Go exécute localement et renvoie le résultat. Les fichiers ne quittent la machine que si leur contenu est explicitement renvoyé au modèle.

## Boucle de l'agent

La boucle vit dans le domaine et ne dépend d'aucun fournisseur ni de l'UI.

1. L'utilisateur envoie un message, ajouté à l'historique de la conversation.
2. Le domaine appelle le port LLM avec l'historique, le prompt système et la liste des outils disponibles.
3. Si le modèle répond par du texte seul : affichage, fin du tour.
4. S'il demande un ou plusieurs appels d'outils, la politique de validation est consultée pour chacun :
   - **Automatique** : exécution directe.
   - **À confirmer** : suspension, attente de la décision de l'utilisateur.
   - **Interdit** : normalement impossible puisque l'outil n'est pas proposé au modèle ; par sécurité, une erreur est quand même renvoyée si l'appel arrive.
5. Les résultats sont ajoutés à l'historique et écrits dans le journal, puis retour à l'étape 2.

### Garde-fous

- Nombre maximum de tours par requête, pour éviter les boucles infinies.
- Annulation possible à tout moment par l'utilisateur (propagée via `context.Context`).
- Un refus de l'utilisateur ne coupe pas la boucle : le modèle reçoit un résultat « refusé par l'utilisateur » et peut proposer une alternative.

### Port de validation (Approver)

Port du domaine appelé avant toute action « à confirmer ». L'adaptateur Wails l'implémente par une boîte de dialogue ; les tests utilisent une fausse implémentation.

## Contrat du port LLM

Une méthode principale, `Complete`, qui reçoit une requête et renvoie un flux d'événements (streaming dès le départ).

### Requête

- Prompt système.
- Historique des messages, dans un format neutre propre au domaine.
- Liste des outils (nom, description, schéma JSON).
- Paramètres : modèle, température, nombre maximum de tokens.

### Événements du flux

- **Texte** : un morceau de texte, affiché au fil de l'eau.
- **Appel d'outil** : une demande complète (nom + arguments).
- **Fin** : raison de l'arrêt et nombre de tokens consommés.

### Capacités

Une méthode indique ce que le modèle sait faire (appel d'outils, images…). Utile car certains modèles locaux sous LM Studio ne gèrent pas les outils.

### Adaptateurs

Chaque adaptateur traduit le format neutre du domaine : un adaptateur Anthropic, un adaptateur compatible OpenAI pour OpenRouter et LM Studio.

## Modules et plugins

Principe : tout est un plugin. Le cœur ne contient que la boucle de l'agent, le registre et la politique de validation. Deux catégories partagent le même contrat : les modules, inclus dans le cœur (tâches, notes, fichiers, emails, recherche web, fournisseurs LLM), et les plugins, ajoutés et installés ensuite par l'utilisateur. Le registre les traite de la même façon.

### Contrat commun aux modules et aux plugins

- **Manifeste** : identifiant, version, description, configuration attendue, permissions demandées.
- **Init** : reçoit sa configuration et les services de l'hôte (journal, stockage, Approver).
- **Tools** : renvoie la liste de ses outils.
- **Shutdown** : libère ses ressources.

### Contrat d'un outil

- Nom préfixé par le plugin (ex. `files.delete`, `docker.list_containers`).
- Description et schéma JSON des arguments.
- Aucun niveau de validation : seul l'utilisateur le fixe, dans sa configuration.
- `Execute(ctx, args)` renvoie un résultat ou une erreur.

### Deux catégories

- **Modules** : écrits en Go, compilés dans l'application, enregistrés au démarrage.
- **Plugins** : modules Wasm isolés par défaut, binaires natifs privilégiés en exception (ex. un futur plugin Docker), ou serveurs MCP distants.

Le package `plugin` natif de Go est écarté : fragile et non portable sous Windows.

## Registre d'outils

- Agrège les outils de tous les plugins actifs.
- Active ou désactive un plugin sans redémarrage.
- Garantit l'unicité des noms grâce au préfixe.
- Fournit au port LLM la liste des outils autorisés, pré-filtrée selon la configuration de l'utilisateur : les outils interdits ne sont jamais envoyés au modèle, ce qui évite des appels inutiles et économise des tokens.

## Politique de validation

- Seul l'utilisateur décide, dans sa configuration, qu'un outil est automatique ou interdit : règle non négociable et non contournable. Les modules sont livrés avec une configuration par défaut prudente, modifiable par l'utilisateur ; tout outil de plugin est « à confirmer » tant que l'utilisateur n'a rien changé.
- Surcharge par outil (`files.delete`) ou par motif (`files.*`, `email.*`).
- Règles conditionnelles possibles sur les arguments, par exemple automatique dans un dossier de travail, à confirmer ailleurs.
- Un outil externe inconnu est à confirmer par défaut.

### Contrôle des permissions dans les modules

- Chaque module vérifie lui-même ses permissions dans sa méthode d'appel, quel que soit l'appelant (agent ou plugin) : annulation si l'outil est interdit, demande de confirmation à l'utilisateur s'il est « à confirmer ».
- Un plugin peut indiquer qu'il souhaite un appel automatique, mais seule la configuration de l'utilisateur pour ce module fait foi.
- Pour éviter les oublis, ce contrôle passe par un composant commun et obligatoire du cœur (un garde de permissions injecté dans chaque module), couvert par des tests qui vérifient qu'aucun outil de module ne s'exécute sans lui.

### Modèle « Commande » (non modifiable)

Go n'ayant ni héritage ni classe abstraite, l'équivalent passe par la composition :

- Un module n'écrit que la logique métier de son outil, via une petite interface (ex. `Handler` avec une méthode `Run`).
- Le cœur enveloppe chaque handler dans un type `Command` dont les champs ne sont pas exportés : il retrouve la permission associée au nom de l'outil, annule si interdit, demande confirmation si nécessaire, journalise, puis appelle `Run`.
- Le registre n'accepte que des `Command` construites par le cœur : aucun chemin d'exécution ne contourne la vérification.
- Ce code appartient au cœur et n'est modifiable ni par les modules ni par les plugins.

### Application aux outils des plugins

- Même type `Command` : pour un outil de plugin, `Run` est un relais vers le module Wasm (ou le processus d'un plugin privilégié). La vérification a lieu dans le cœur, avant que le plugin ne reçoive l'appel.
- **Double contrôle** : l'appel d'un outil de plugin par l'agent vérifie la permission de cet outil (nom préfixé, ex. `docker.list_containers`) ; un appel de module par ce plugin passe par la `Command` du module et sa propre permission. Les deux doivent être autorisées.
- Une confirmation de l'outil du plugin ne vaut pas pour ses appels de modules : chaque appel « à confirmer » est redemandé, et la fenêtre affiche la chaîne complète (ex. « le plugin Docker veut envoyer cet email »).
- Le journal enregistre toute la chaîne d'appel.
- Garantie totale pour les plugins Wasm ; un plugin privilégié peut accéder directement au système, d'où son statut d'exception avec revue renforcée.

## Conversations et mémoire

Deux besoins distincts : l'historique des conversations (domaine) et la mémoire à long terme (plugin).

### Historique des conversations

- Port `ConversationStore` : enregistre chaque conversation avec ses messages, appels d'outils et résultats.
- Adaptateur SQLite : un seul fichier local, recherche plein texte.

### Mémoire à long terme

- Faits durables sur l'utilisateur : préférences, contacts fréquents, habitudes.
- Implémentée comme module, avec les outils `memory.save` et `memory.search` : le modèle décide lui-même quoi retenir.

### Longues conversations

- Quand l'historique approche de la limite de contexte du modèle, les anciens messages sont résumés et les récents gardés en entier.
- La limite dépend du modèle (exposée par les capacités du port LLM) ; point crucial pour les modèles locaux à contexte court.

## Configuration et secrets

Un fichier YAML pour les réglages, le coffre-fort du système pour les clés API.

### Fichier de configuration

- Format YAML, dans le dossier de configuration standard (`os.UserConfigDir`).
- Quatre parties : fournisseurs LLM et modèles, plugins activés et leurs réglages, règles de validation, dossiers autorisés.

### Clés API

- Jamais stockées dans le fichier : celui-ci ne contient qu'une référence.
- Stockage dans le coffre-fort du système via go-keyring : Trousseau (macOS), Gestionnaire d'identifiants (Windows), Secret Service (Linux).
- Variable d'environnement en solution de secours.

### Architecture

- Port de configuration et port de secrets, chacun avec son adaptateur.
- Chaque plugin décrit sa configuration dans son manifeste : validation au démarrage et génération automatique des écrans de réglages.

## Interface utilisateur

Une interface de chat classique, enrichie de vues dédiées fournies par les plugins.

### Vues des modules

- Chaque outil renvoie des données structurées avec un type de vue (ex. « liste de tâches », « brouillon d'email »).
- Le front associe chaque type de vue à un composant React soigné et dédié.
- Tous les modules ont leurs vues : tâches, notes, emails, fichiers, recherche web.
- La vue sert aussi d'écran de validation : le brouillon d'email s'affiche, l'utilisateur le modifie puis clique sur Envoyer. L'Approver et l'interface ne font qu'un.

### Vues des plugins

- Un plugin peut fournir son MCP et son code front, sous forme de web components (HTML, JS).
- Exécution dans un iframe isolé, communication uniquement par messages avec l'hôte, aucun accès aux bindings Go.
- Piste à vérifier : s'aligner sur l'extension MCP Apps pour être compatible avec l'écosystème.

## Registre distant de plugins

- Catalogue distant consultable depuis l'application : nouveautés, recherche, détails.
- Installation à chaud, sans réinstaller ni redémarrer l'application.
- À l'installation, les fichiers distants sont téléchargés, vérifiés (empreinte, signature) et copiés localement ; seule cette copie est exécutée.
- Version figée ; les mises à jour sont proposées et appliquées avec l'accord de l'utilisateur.
- Les permissions demandées par le plugin sont affichées et acceptées à l'installation.

### Plugins backend

- Go ne charge pas de package à chaud : un plugin backend est un module WebAssembly exécuté par wazero dans un espace isolé ; seuls les plugins privilégiés sont des binaires natifs lancés en sous-processus.
- Un plugin expose ses outils selon le protocole MCP : via les fonctions de l'hôte pour un plugin Wasm, via stdio pour un plugin privilégié.
- MCP plutôt que gRPC (go-plugin) : compatibilité avec tout l'écosystème MCP, plugins dans n'importe quel langage, aucun port réseau, protocole déjà bidirectionnel. Les performances de gRPC sont sans effet face à la latence des modèles, et le typage est apporté par les clients générés du SDK.
- Le registre fournit un seul fichier Wasm pour tous les systèmes, accompagné de ses web components éventuels ; seuls les plugins privilégiés ont un binaire par système et architecture.
- Stockage dans le répertoire de plugins de l'application.

### Confiance et revue

- Chaque plugin est obligatoirement revu par l'équipe, même sur le dépôt open source.
- Après revue, le binaire est compilé par l'équipe à partir du code source revu, puis signé avec sa clé.
- L'application refuse tout binaire ou fichier front dont la signature est invalide.

### Format d'un plugin

Un plugin est une archive à structure fixe :

- **`plugin.yaml`** (obligatoire) : identifiant, version, auteur, description, version minimale de l'application, permissions demandées, schéma de configuration, types de vues fournis, type de plugin (Wasm ou privilégié), outils de modules utilisés, domaines réseau autorisés.
- **`bin/`** (optionnel) : le module backend plugin.wasm, ou le binaire natif pour un plugin privilégié.
- **`ui/`** (optionnel) : les web components.
- Icône et README.

Combinaisons possibles : backend seul, interface seule, ou manifeste seul pointant vers un serveur MCP distant (URL).

Une seule archive pour tous les systèmes ; seuls les plugins privilégiés ont une archive par système et architecture.

### Index du registre

Le registre distant est un index : pour chaque plugin, ses versions ; pour chaque version, le lien de chaque archive avec son empreinte et sa signature.

## Cycle de vie des plugins

Cinq états : installé, activé, démarré, arrêté, en échec.

### Démarrage

- Au lancement de l'application, chaque plugin activé est démarré ; la poignée de main MCP récupère sa liste d'outils.
- La liste est mise en cache, pour permettre plus tard un démarrage au premier appel.

### Surveillance

- Le backend suit chaque processus. En cas de plantage : relance automatique avec délai croissant.
- Après trois échecs : état « en échec », outils retirés de la liste envoyée au modèle, utilisateur prévenu.
- Délai maximum par appel d'outil ; l'annulation de l'utilisateur est transmise au plugin.

### Arrêt et mises à jour

- Demande d'arrêt, puis arrêt forcé après quelques secondes sans réponse.
- Mise à jour : arrêt de l'ancienne version, remplacement des fichiers, démarrage de la nouvelle.

### Dépendances

- Aucun plugin n'appelle directement un autre plugin : l'agent orchestre.
- Un manifeste peut exiger une version minimale de l'application ou la présence d'un module.

### Appel des modules par les plugins

- L'hôte expose les outils des modules aux plugins via une API locale (serveur MCP de l'hôte, sur un canal dédié protégé par un jeton).
- Le manifeste déclare les outils de modules utilisés (ex. `files.read`, `email.send`) ; l'utilisateur les accepte à l'installation.
- Ces appels passent par le même registre et la même politique de validation : un `email.send` demandé par un plugin reste à confirmer.
- Le journal enregistre le plugin appelant.

## Organisation du dépôt

Le domaine n'importe que les ports, jamais les adaptateurs ; seul `cmd/assistant` assemble les pièces.

```
assistant/
├── go.mod
├── Taskfile.yml              tâches de build (Wails v3 utilise Task)
├── cmd/assistant/            main.go : composition root, branche tout
├── internal/
│   ├── domain/
│   │   ├── agent/            boucle de l'agent, limite de tours, annulation
│   │   ├── conversation/     Conversation, Message, Part, contamination
│   │   ├── policy/           résolution des permissions, règles par motif
│   │   └── summary/          résumé des longues conversations
│   ├── command/              Command, Handler, Effects, garde de permissions
│   ├── registry/             agrégation des commandes, filtrage des interdits
│   ├── ports/                LLM, Approver, ConversationStore, Journal, Secrets, Config, Notifier
│   ├── adapters/
│   │   ├── wails/            services exposés au front, Approver, Notifier
│   │   ├── sqlite/           conversations, journal, coûts
│   │   ├── keyring/
│   │   ├── yamlconfig/       chargement, validation, détection des modifs externes
│   │   ├── wasmhost/         wazero, fonctions de l'hôte, capacités
│   │   ├── nativehost/       plugins privilégiés en sous-processus
│   │   └── mcpclient/        serveurs MCP distants
│   ├── modules/
│   │   ├── todo/  notes/  files/  email/  websearch/  memory/
│   │   └── providers/anthropic/  providers/openai/
│   └── plugins/
│       ├── catalog/          client du registre distant
│       ├── installer/        téléchargement, vérification, copie locale
│       ├── signing/          clés, signatures, auteurs de confiance
│       ├── lifecycle/        démarrage, surveillance, relance, arrêt
│       └── devkit/           éditeur local, compilation Go et TypeScript
├── pkg/sdk/                  SDK Go public, clients typés générés
├── sdk-ts/                   SDK TypeScript pour QuickJS
├── frontend/
│   └── src/
│       ├── app/              shell : mise en page, routes, providers, init
│       ├── features/
│       │   ├── chat/         fil, blocs d'outils, bandeau de contamination
│       │   ├── approval/     fenêtre de validation
│       │   ├── conversations/ liste, recherche, épinglage
│       │   ├── todo/  notes/  email/  files/  websearch/
│       │   ├── notifications/
│       │   ├── settings/     formulaires générés depuis les manifestes
│       │   ├── plugin-catalog/
│       │   ├── plugin-host/  hôte iframe des web components
│       │   ├── plugin-editor/
│       │   └── costs/        suivi des coûts
│       ├── shared/
│       │   ├── ui/           bibliothèque de composants sans logique métier
│       │   ├── lib/          utilitaires génériques
│       │   └── types/
│       └── bindings/         généré par Wails, jamais édité
├── examples/plugins/         plugins d'exemple en Go et en TypeScript
├── tools/codegen/            génération des clients typés du SDK
├── docs/
│   ├── conception.md
│   ├── design-brief.md
│   └── adr/                  décisions d'architecture, une par fichier
├── testdata/                 réponses LLM enregistrées, faux serveurs
└── .github/workflows/        CI, builds par système, signature
```

- `command` et `registry` sont des packages à part : noyau de sécurité isolé et facile à auditer.
- `docs/adr` : une fiche par décision d'architecture (ex. Wasm plutôt que binaires natifs, MCP plutôt que gRPC).
- SDK dans le même dépôt pour la V0, pour rester synchronisés.

### Frontend : architecture par features

- Chaque feature est autonome : `components/`, `hooks/`, `api/` (appels aux bindings Wails), `model/` (types et état), `index.ts`.
- `index.ts` est l'API publique de la feature : aucun import profond depuis l'extérieur.
- Une feature n'importe jamais une autre feature ; la composition se fait dans `app/`. Dépendances autorisées : `app` → `features` → `shared`.
- Les seuls accès aux bindings Wails passent par le dossier `api/` de chaque feature.
- Règles imposées par l'outillage (ESLint, frontières d'imports), pas seulement par convention.

`pkg/sdk` : kit public pour les auteurs de plugins, permettant d'écrire un serveur MCP et un manifeste en quelques lignes. Il expose aussi des clients typés pour appeler les modules (ex. `sdk.Files.Read`, `sdk.Email.Send`), générés à partir des schémas des outils des modules : le plugin appelle une fonction Go, le SDK passe par le canal local de l'hôte.

## Stratégie de tests

1. **Domaine** : tests unitaires de la boucle avec un faux LLM scénarisé (appels d'outils, refus, limite de tours, annulation), sans réseau.
2. **Adaptateurs** : tests d'intégration réels. SQLite sur base temporaire, fournisseurs LLM sur réponses enregistrées et rejouées, email sur faux serveur IMAP/SMTP local.
3. **Plugins** : plugin de test minimal compilé pendant les tests (démarrage, plantage et relance, délai maximum, vérification de signature).
4. **Interface** : tests de bout en bout des parcours clés (valider un brouillon d'email, refuser une suppression).

**Évaluations** : batterie lancée à la main avec de vrais modèles, pour vérifier le choix des bons outils et comparer les modèles, notamment locaux.

## Distribution de l'application

- **macOS** : certificat Developer ID et notarisation Apple.
- **Windows** : certificat de signature de code, pour éviter les avertissements SmartScreen.
- **Linux** : AppImage ou paquet .deb.
- Compilation par CI (ex. GitHub Actions), une machine par système.
- **Mises à jour automatiques** : manifeste signé, téléchargement, vérification de la signature, remplacement de l'exécutable. Même principe que les plugins.
- À vérifier : ce que Wails v3 propose déjà pour les mises à jour.

## Suivi des tokens et des coûts

- L'événement de fin du port LLM fournit la consommation, enregistrée dans SQLite avec le fournisseur et le modèle.
- Grille de prix configurable (les tarifs changent) : coût par conversation, par jour, par mois.
- Alerte de budget optionnelle.
- Modèles locaux : coût nul, tokens toujours comptés.

## Sécurité : injection de prompt

Tout contenu externe est considéré comme non fiable. Toute action à effet de bord qui suit son entrée dans la conversation doit être validée par l'utilisateur.

- **Provenance** : chaque message porte son origine (utilisateur, outil, contenu externe). Le contenu externe est encapsulé et signalé comme tel au modèle.
- **Marquage des outils** : chaque outil déclare si son résultat est non fiable (ex. `email.read`, `web.search`, lecture de fichiers téléchargés).
- **Contamination de session** : dès qu'un résultat non fiable entre dans le contexte, la conversation est marquée contaminée. On ne peut pas savoir de façon fiable quelle action découle de quel texte : toute action sortante ou à effet de bord (envoi, écriture, suppression, requête web) devient « à confirmer », quelle que soit la configuration.
- Le marquage du contenu n'est qu'une défense parmi d'autres : le modèle peut quand même être manipulé, c'est la validation qui fait foi.

**Bandeau d'information** : dès qu'une conversation est contaminée, un bandeau l'indique à l'utilisateur, par exemple « Cette conversation contient du contenu extérieur : toutes les actions demanderont une validation humaine ».

## Sécurité : isolation des plugins

Décision : WebAssembly est le format par défaut des plugins. Les permissions du manifeste sont ainsi réellement appliquées, et non plus seulement déclarées.

- **Plugins Wasm (par défaut)** : exécutés en Go avec wazero, sans dépendance. Aucun accès aux fichiers ni au réseau par défaut ; seules les fonctions de l'hôte autorisées par le manifeste sont disponibles. Chaque appel passe par la validation. Un seul fichier pour tous les systèmes.
- **Plugins privilégiés (exception)** : binaires natifs pour les besoins système (ex. Docker). Revue renforcée, avertissement explicite à l'installation.
- **Serveurs MCP distants** : traités comme contenu non fiable, avec avertissement indiquant que les données quittent la machine.
- Contrepartie : langages limités à ceux qui compilent bien en Wasm (Go, Rust…).
- Un plugin ne déclare aucun niveau de validation : seul l'utilisateur le fixe (voir « Politique de validation »).

Les sections « Plugins backend » et « Format d'un plugin » sont alignées sur cette décision.

## Sécurité : protection de la configuration

L'agent ne doit jamais pouvoir modifier ses propres permissions.

1. **Zones interdites en dur** : dossier de configuration, dossier des plugins, base SQLite et journal sont toujours inaccessibles au module fichiers, quels que soient les dossiers autorisés. Liste codée dans le cœur, non configurable.
2. **Aucun outil de modification des permissions** : elles ne se changent que depuis l'interface, par une action directe de l'utilisateur, jamais via l'agent.
3. **Détection des modifications externes** : une modification du fichier faite hors de l'application n'est jamais appliquée en silence ; au démarrage, les changements sont affichés et l'utilisateur doit les confirmer.

## Interfaces Go des ports (première version)

Six ports, tous dans `internal/ports`. Les outils n'ont pas de port libre : côté domaine, ce sont des `Command` construites par le cœur à partir des `Handler` des modules et des plugins, pour qu'aucun chemin ne contourne la sécurité.

```go
type LLM interface {
    Complete(ctx context.Context, req Request) (<-chan Event, error)
    Capabilities() Capabilities
}

type Approver interface {
    Approve(ctx context.Context, req ApprovalRequest) (Decision, error)
}

type ConversationStore interface {
    Save(ctx context.Context, c Conversation) error
    Load(ctx context.Context, id ConversationID) (Conversation, error)
    Search(ctx context.Context, query string) ([]ConversationSummary, error)
}

type Journal interface {
    Record(ctx context.Context, e JournalEntry) error
}

type Secrets interface {
    Get(ctx context.Context, ref SecretRef) (string, error)
}

type Config interface {
    Load(ctx context.Context) (Settings, error)
    Watch(ctx context.Context) (<-chan ConfigChange, error)
}
```

- **LLM** : flux d'événements (texte, appel d'outil, fin) et capacités du modèle.
- **Approver** : décision de validation de l'utilisateur.
- **ConversationStore** : sauvegarde, chargement, recherche.
- **Journal** : enregistrement des actions (métadonnées par défaut).
- **Secrets** : lecture par référence uniquement.
- **Config** : chargement et surveillance, pour détecter les modifications externes.

### Types du port LLM

```go
type Request struct {
    Model       string
    System      string
    Messages    []Message
    Tools       []ToolSpec
    MaxTokens   int
    Temperature *float64
}

type Message struct {
    Role    Role      // user, assistant, tool
    Parts   []Part
    Origin  Origin    // user, tool, external
}

type Part interface{ isPart() }   // TextPart, ToolCallPart, ToolResultPart, ImagePart, AttachmentPart

type ToolSpec struct {
    Name        string
    Description string
    InputSchema json.RawMessage
}

type Event interface{ isEvent() }

type TextDelta struct{ Text string }
type ToolCall  struct{ ID, Name string; Args json.RawMessage }
type Done      struct{ Reason StopReason; Usage Usage }
type Failure   struct{ Err error; Retryable bool }
```

- **Messages en parties** : un message peut contenir du texte et plusieurs appels d'outils, comme chez les deux fournisseurs.
- **Origine** : l'adaptateur encapsule le contenu externe avant l'envoi ; le domaine marque la session contaminée.
- **Interfaces fermées** : `Part` et `Event` ont une méthode non exportée, seul le package définit les variantes ; le domaine les traite par `switch` sur le type.
- **Failure** : indique si l'erreur permet de réessayer (réseau, limites de débit).

### Types du port Approver

```go
type ApprovalRequest struct {
    ID           ApprovalID
    Tool         string            // ex. email.send
    Args         json.RawMessage
    View         ViewType          // vue dédiée : brouillon d'email, suppression de fichiers…
    Chain        []Caller          // agent → plugin docker → email.send
    Reason       ApprovalReason    // policy ou contaminated
    Conversation ConversationID
}

type Decision struct {
    Verdict      Verdict           // approved, rejected
    EditedArgs   json.RawMessage   // arguments modifiés par l'utilisateur
    Note         string            // message renvoyé au modèle en cas de refus
    Scope        Scope             // once, session
}
```

- **EditedArgs** : l'utilisateur modifie avant de valider (ex. brouillon d'email) ; les arguments modifiés sont revalidés contre le schéma de l'outil.
- **Reason** : l'interface affiche la cause de la demande (configuration ou session contaminée).
- **Note** : explication du refus transmise au modèle, qui ajuste sa proposition.
- **Scope** : « une fois » ou « pour cette session », jamais « toujours » ; un changement permanent se fait uniquement dans les réglages. Session contaminée : seul « une fois » est proposé.
- Sans réponse, la demande vaut refus ; jamais de validation automatique par expiration.

### Types Conversation, JournalEntry et Settings

```go
type Conversation struct {
    ID           ConversationID
    Title        string
    Messages     []Message
    Summary      *Summary          // résumé des anciens messages
    Contaminated bool
    Provider     string
    Model        string
    CreatedAt    time.Time
    UpdatedAt    time.Time
}

type JournalEntry struct {
    At           time.Time
    Conversation ConversationID
    Chain        []Caller
    Tool         string
    ArgsDigest   string            // "sha256:" + hex SHA-256 of the executed arguments, never their content
    Decision     DecisionKind      // auto, approved, rejected, forbidden
    Outcome      Outcome           // success, error, cancelled
    Duration     time.Duration
    Warnings     []string          // codes of a successful call, e.g. email.sent_copy_failed
    Detail       json.RawMessage   // mode débogage uniquement
}

type Settings struct {
    Providers      []ProviderConfig
    DefaultModel   string
    Modules        map[string]ModuleConfig
    Plugins        map[string]PluginConfig
    Permissions    []PermissionRule // outil ou motif → auto, confirm, forbidden
    AllowedFolders []string
    Notifications  NotificationSettings
    Budget         *BudgetConfig
}
```

- **Conversation** : l'état contaminé est persisté ; une conversation rouverte reste contaminée.
- **JournalEntry**: metadata only — a SHA-256 digest of the arguments, never their content, and the warnings of a successful call as codes ([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)); the detail in debug mode only; decision and outcome kept apart (an approved call may fail).
- **Settings** : lecture seule pour le domaine, chargé, validé puis figé ; seul l'adaptateur de configuration, déclenché par l'interface, produit une nouvelle version. Les fournisseurs portent une `SecretRef`, jamais la clé.

### Type Command

```go
// package command — dans le cœur
type Handler interface {
    Spec() ToolSpec
    Effects() Effects          // ReadOnly ou SideEffect, sortie Trusted ou Untrusted
    Run(ctx context.Context, args json.RawMessage) (Output, error)
}

type Command struct {
    handler  Handler
    effects  Effects
    policy   Policy
    approver ports.Approver
    journal  ports.Journal
    schema   *jsonschema.Schema
    timeout  time.Duration
}

type Invocation struct {
    Conversation ConversationID
    Chain        []Caller
    Contaminated bool
}

func (c *Command) Execute(ctx context.Context, inv Invocation, args json.RawMessage) (Result, error)
```

Déroulé de `Execute`, toujours dans cet ordre :

1. **Intégrité** : une commande non construite par le cœur (valeur vide) refuse de s'exécuter.
2. **Validation des arguments** contre le schéma de l'outil.
3. **Résolution de la permission** ; session contaminée et outil à effet de bord : « automatique » devient « à confirmer ».
4. **Interdit** : refus immédiat, journalisé.
5. **Preparation**: a handler that implements `Preparer` completes its arguments (read-only and fast: settings and secrets, plus at most one bounded lookup through a module's read port, [ADR 0026](../adr/0026-reply-threading.md)); the prepared arguments are revalidated, then approved, run and journaled. A refusal is `invalid_args`, any other error `failed`, before any approval ([ADR 0021](../adr/0021-tool-preparation.md)).
6. **À confirmer** : appel de l'Approver ; refus renvoyé au modèle avec la note ; arguments modifiés revalidés. A tool declared `OnceOnly` is offered the scope "once" only and never covered by a session grant.
7. **Exécution** de `Run`, avec délai maximum et annulation transmise.
8. **Journal**, quelle que soit l'issue.
9. **Marquage du résultat** non fiable par la commande, jamais par le handler.
   A handler can only raise the mark for one result (`Output.External`, a downloaded file), never lower it: see [ADR 0012](../adr/0012-handler-raises-untrusted-mark.md).

Le registre n'accepte que des `*Command`, obtenues uniquement par le constructeur du cœur.

### Niveaux de confiance des déclarations `Effects`

| Source | Traitement de la déclaration |
| --- | --- |
| Modules | Déclaration dans le code relu du cœur : fiable. |
| Plugins Wasm relus et signés | Déclaration appliquée par les capacités : un plugin en lecture seule ne reçoit que des fonctions de l'hôte en lecture seule. Sortie non fiable déduite des capacités (réseau, lecture d'emails…). |
| Plugins privilégiés relus | Confiance dans la revue ; la vérification de la déclaration est un point obligatoire de la grille de relecture. |
| Serveurs MCP distants | Invérifiable : toujours effet de bord et sortie non fiable. |

## Plugins locaux et éditeur intégré

L'utilisateur peut créer ses propres plugins dans l'application, hors registre. Sur sa machine, il reste maître : le cadre informe et protège contre les erreurs, il ne bloque pas.

### Niveau de confiance « local »

- Badge « local, non relu » partout où le plugin apparaît, y compris dans les fenêtres de validation.
- Préfixe `local.` sur tous ses outils : il ne peut jamais se faire passer pour un plugin du registre.
- Wasm par défaut ; plugin privilégié (binaire natif) autorisé si l'utilisateur le choisit explicitement, avec un avertissement clair : l'isolation ne s'applique plus.
- Signature avec une clé propre à la machine, rangée dans le coffre-fort du système.

### Partage entre utilisateurs

- Plugin signé avec la clé de la machine : reconnu comme créé par l'utilisateur, simple badge local.
- Plugin signé avec une autre clé : avertissement « auteur inconnu, êtes-vous sûr ? ». L'utilisateur peut déclarer qu'il fait confiance à cet auteur (sa clé), comme la confiance dans les auteurs d'extensions de VS Code ; les plugins suivants de cet auteur ne redemandent plus.
- La liste des auteurs de confiance se gère dans les réglages et peut être révoquée.

### Éditeur

- Vue dédiée : éditeur de code (Monaco), modèles de départ fournis par le SDK, formulaire du manifeste.
- Console de test : appel manuel des outils, détail des appels à l'hôte et des permissions.
- Sources dans un dossier de travail dédié, recompilation automatique.

### Langages

- **Go** : compilation en Wasm via Go ou TinyGo, détectés sur la machine ou téléchargés à la demande.
- **TypeScript** : exécuté par QuickJS compilé en Wasm, sans chaîne de compilation lourde (piste à vérifier). SDK TypeScript équivalent au SDK Go.

### Règles non négociables

- L'assistant peut aider à écrire le plugin, mais compiler, activer, accorder des capacités ou passer en privilégié restent des gestes directs de l'utilisateur dans l'interface, jamais via l'agent.
- Un nouveau build qui demande de nouvelles capacités redemande l'accord de l'utilisateur.
- Les permissions de l'utilisateur sur les modules s'appliquent toujours aux appels du plugin.

### Soumission au registre

Bouton « Soumettre » : export de l'archive et ouverture d'une proposition sur le dépôt. Circuit habituel ensuite : revue, recompilation par la CI, signature.

## Fonctionnalités

### 1. Tâches

To-do list stockée dans un fichier local (Markdown ou JSON). Ajouter, lister, modifier, terminer, supprimer.

E8-4 delivers `tasks.add`, `tasks.list`, `tasks.update`, `tasks.complete` and `tasks.delete`, on a Markdown checklist `tasks.md` in the data folder, readable and editable by hand (one task per line, its id, due date and priority in a trailing comment). Every operation rereads the file; writes are atomic. The five tools are automatic by default; a tainted conversation asks for every change.

### 2. Notes

Prise de notes stockées localement, recherche dans les notes.

E8-6 delivers `notes.create`, `notes.read`, `notes.update` (replace or append), `notes.search` and `notes.list`, behind a `NoteStore` port. The first adapter keeps one Markdown file per note in the `notes` folder of the data folder, with a YAML front matter (id, title, dates); hand-written Markdown files are notes too. Every call rereads the folder; writes are atomic. The five tools are automatic by default; a tainted conversation asks for every change.

### 3. Emails

Lire, chercher et envoyer des emails, sur plusieurs comptes à la fois. Dès la V0 : IMAP/SMTP, Gmail, Outlook et l'application de messagerie installée, derrière un port dédié.

### 4. Fichiers

Chercher par nom ou par contenu, lire, créer, déplacer, supprimer. Accès limité à des dossiers autorisés.

E8-1 delivers `files.search` and `files.read`. The allowed folders are read from the current settings on every call; a downloaded file (system marker, or under the Downloads folder) is external content and taints the conversation ([ADR 0012](../adr/0012-handler-raises-untrusted-mark.md)).

E8-2 delivers `files.create`, `files.move` and `files.delete`. Every path is checked for writing (a protected zone, or a folder that contains one, is refused); a write goes through a temporary file renamed into place; nothing is ever overwritten unless `files.create` is asked to. Only files and empty folders are deleted, for good. By default creating and moving are automatic and deleting is "to confirm"; a rule of the user overrides these defaults.

E8-3 delivers the files view: a search shows its results in the thread (name, folder, size, modification date, line and snippet of a content match), a read shows a preview (monospace text, truncated notice, "downloaded · untrusted" badge). Clicking a result previews the file in the side panel, read-only and through the same folder rules, without involving the model. The confirmation of a deletion lists every file concerned.

### 5. Boucle de validation

Chaque outil a un niveau de risque configurable :

- **Automatique** : exécuté sans demander.
- **À confirmer** : l'utilisateur doit valider avant exécution.
- **Interdit** : jamais exécuté.

Par défaut, la suppression de fichiers et l'envoi d'emails sont à confirmer. La configuration est modifiable par l'utilisateur.

### 6. Recherche web

Via une API (Brave, Tavily…) derrière un port, pour changer de fournisseur facilement.

### 7. Interface générative

Le modèle peut renvoyer du code front (React) affiché à la volée. Sécurité : exécution dans un iframe isolé (sandbox) sans accès aux bindings Go, ou alternative par assemblage de composants prédéfinis décrits en JSON.

### 8. Journal des actions

Trace of every action run. By default only metadata is recorded: the tool called, a SHA-256 digest of the arguments (never their content), the approval decision, the outcome and its warnings as codes, the call chain, the time ([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)). Les contenus complets (emails, fichiers, résultats) ne sont enregistrés qu'en mode débogage, avec une durée de conservation limitée (ex. 30 jours).

### 9. Notifications

L'application gère des notifications, natives du système et dans un centre de notifications interne.

- **Cas d'usage** : validation en attente pendant que l'application est en arrière-plan, tâche planifiée terminée, plugin en échec, alerte de budget, nouvel email important.
- **Port `Notifier`** dans le domaine ; adaptateur Wails pour les notifications natives (support de Wails v3 à vérifier).
- Un clic ouvre la conversation ou la vue concernée.
- Modules et plugins peuvent notifier via une fonction de l'hôte, déclarée dans le manifeste ; l'utilisateur règle les notifications par source.
- Contenu minimal dans la notification système (pas de contenu sensible visible sur l'écran verrouillé).

## Ordre de livraison des modules

- **Dès le départ** : modules fournisseurs Anthropic et compatible OpenAI (OpenRouter, LM Studio).

1. **Vague 1 – Fichiers, tâches, notes** : aucune dépendance externe ; permet de tester la boucle, la validation (suppression de fichiers) et les premières vues dédiées.
2. **Vague 2 – Recherche web, mémoire** : simples à réaliser, forte valeur.
3. **Vague 3 – Emails** : le plus complexe (IMAP, SMTP, authentification, vue de brouillon), une fois le socle solide.

## Plugins envisagés ensuite

Par ordre d'utilité pour un rôle d'assistante de direction :

1. **Agenda** : lire et créer des événements, trouver un créneau libre ; complémentaire des emails.
2. **Contacts** : retrouver adresses et numéros (« écris à Marie »).
3. **Lecture de documents** : extraire le texte de PDF, Word, Excel.
4. **Tâches planifiées** : actions récurrentes (ex. résumé des emails chaque lundi) ; rend l'assistant proactif.
5. **Presse-papiers et captures d'écran** : résumer le contenu copié, analyser l'écran.
6. **Dictée vocale** : transcription, éventuellement locale avec Whisper.

Plus tard, en plugins externes : connecteurs Notion, Google Drive, etc.

## Fonctionnalités prévues après la V0

- **Contenu sensible réservé au local** : chaque fournisseur porte un niveau (local ou distant), toujours affiché dans l'interface. L'utilisateur peut marquer des dossiers ou des expéditeurs comme sensibles ; leur contenu n'est alors envoyé qu'aux modèles locaux.

## Prochaines étapes

- Aucun point ouvert pour l'instant.

Les autres sujets sont traités dans les sections ci-dessus.
