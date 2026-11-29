# Proposition : modèle de licence pour Kleia

## Contexte

Kleia n'a aucun fichier `LICENSE` (dépôt privé, un seul auteur), alors que la
landing page annonce déjà « Open source ». Tu veux un modèle inspiré de Twenty :
cœur libre, SDK permissif, fonctionnalités Entreprise payantes à terme.

**Périmètre choisi : proposition seule.** Rien n'est modifié dans le dépôt. Ce
document est le livrable ; la mise en place (section 6) attend ton feu vert.

Titulaire du copyright : **EURL Abondances Productions**.

## 1. Le modèle : quatre zones

| Zone | Contenu dans le dépôt | Licence |
|---|---|---|
| **Cœur** | `cmd/assistant`, `internal/**`, `frontend/**`, `toolkit/`, `tools/`, `features/`, `docs/`, et les futurs `cmd/toolkit-gateway` et serveur Kleia (ADR 0045) | **AGPL-3.0-only** + exception plugins |
| **Kit de développement** | `pkg/sdk`, `sdk-ts`, `examples/plugins`, plus les contrats publics (schéma de `plugin.yaml`, fichiers `.proto` de `kleia.toolkit.v1`) | **MIT** |
| **Entreprise** | futurs dossiers `internal/ee/**` et `frontend/src/ee/**` | **Licence commerciale Kleia** (code visible, usage en production payant) |
| **Non licencié** | nom et logos Kleia, identifiants OAuth officiels (ADR 0041, 0049), clé de signature des plugins, registre officiel | Politique de marque (`TRADEMARK.md`) |

Les dépendances tierces gardent leur propre licence.

### L'exception plugins (section 7 de l'AGPL)

Calquée sur la « Twenty Application Exception ». Un plugin, un serveur MCP, un
skill ou un client n'est **pas** soumis à l'AGPL s'il parle à Kleia uniquement
par ses interfaces d'extension et n'incorpore pas son code :

- le manifeste et l'archive de plugin (`plugin.yaml`, ADR 0033) ;
- l'ABI de l'hôte Wasm (ADR 0034) ;
- le protocole MCP, côté hôte et côté client ;
- les SDK publiés ;
- l'API gRPC du toolkit et la future API du serveur.

Limites, comme chez Twenty : l'exception ne couvre pas un Kleia modifié et ne
donne aucun droit sur la marque.

## 2. Ce que ça permet

| Qui | Peut | Doit |
|---|---|---|
| Utilisateur, entreprise incluse | Utiliser Kleia gratuitement, y compris à titre commercial | Rien |
| Auteur de plugin | Publier un plugin sous la licence de son choix, propriétaire comprise | Rien |
| Fork redistribué | Modifier et redistribuer | Publier ses sources en AGPL, changer de nom, utiliser ses propres identifiants OAuth et sa propre clé de signature |
| Hébergeur d'un serveur ou gateway modifié | L'exposer à des utilisateurs | Leur donner les sources (section 13) |
| Client Entreprise | Utiliser `ee/` en production | Avoir un abonnement valide |
| Tout le monde | Lire, modifier et tester `ee/` en développement | Ne pas l'utiliser en production ni le redistribuer |

Abondances Productions, comme titulaire, n'est pas liée par l'AGPL : elle peut
distribuer des binaires signés, vendre l'offre Entreprise et accorder des
licences commerciales sur le cœur.

## 3. Ce que j'adapte par rapport à Twenty

- **Un dossier `ee/` plutôt qu'un commentaire par fichier.** La frontière
  devient vérifiable par les outils déjà en place : une règle depguard
  (« le cœur n'importe jamais `internal/ee` ») et la règle ESLint
  `kleia/feature-boundaries`. Le code Entreprise se branche par les ports, dans
  la racine de composition. Un job CI prouve que Kleia compile et passe ses
  tests sans `ee/`, pour garantir qu'une version 100 % AGPL existe toujours.
- **Clé de licence vérifiée hors ligne.** Kleia vérifie déjà des signatures
  Ed25519 pour les plugins (`internal/plugins/signing`) ; la même mécanique
  peut valider une clé Entreprise sans serveur ni télémétrie.
- **AGPL sur une application de bureau.** Pour le bureau, elle agit comme une
  GPL (l'obligation naît à la distribution). La clause réseau ne joue que pour
  le serveur et la gateway, ce qui est exactement là où un concurrent pourrait
  revendre Kleia en SaaS.
- **La frontière MIT est déjà gardée.** `pkg/sdk/imports_test.go` interdit au
  SDK d'importer `internal/` : le code MIT ne peut pas embarquer du code AGPL.
- **Clause « vos modifications nous appartiennent ».** Twenty l'a dans sa
  licence commerciale. En droit français, une cession de droits d'auteur aussi
  générale est fragile. Je propose de la remplacer par : « les modifications de
  `ee/` ne sont utilisables qu'avec un abonnement valide », et de passer par le
  CLA pour les contributions.

## 4. Contributions : ce que fait Twenty

Twenty a un **CLA** (`.github/CLA.md`), court :

- le contributeur **reste propriétaire** de son code ;
- il accorde à Twenty et aux utilisateurs une licence perpétuelle, gratuite,
  irrévocable, avec droit de sous-licencier, plus une licence de brevet ;
- il garantit que le code est le sien ou sous licence compatible.

Il n'y a **pas de signature** : un bot commente la première PR d'un
contributeur avec « en soumettant cette PR, vous acceptez le CLA ».

**Ma recommandation :** reprendre ce texte (il suffit pour réutiliser une
contribution côté Entreprise), mais demander une acceptation explicite : une
case à cocher dans le modèle de PR, ou le bot CLA Assistant. Une acceptation
tacite est plus contestable. À mettre en place avant d'ouvrir le dépôt ; d'ici
là, tu es seul auteur et rien ne presse.

## 5. Idées de fonctionnalités Entreprise

**Règle de tri :** est Entreprise ce dont l'acheteur est un administrateur, un
RSSI ou un service conformité. Reste libre tout ce qui sert un utilisateur
seul.

**Promesse à écrire noir sur blanc :** rien de ce qui existe aujourd'hui ne
passe en payant. Le cœur de sécurité, la politique de validation, le journal,
les plugins, les modèles locaux, le mode incognito et le serveur auto-hébergé
mono-utilisateur restent libres.

| Famille | Fonctionnalités | S'appuie sur |
|---|---|---|
| **Identité** | SSO (SAML, OIDC), provisionnement SCIM, équipes et rôles, serveur multi-utilisateur | Serveur ADR 0045 ; identité déjà prévue dans la gateway toolkit |
| **Gouvernance centrale** | Politique de validation poussée par l'organisation, listes de fournisseurs, modèles, dossiers et serveurs MCP autorisés, déploiement par MDM | Politique et `Command` (ADR 0005) |
| **Plugins d'entreprise** | Registre privé, clé de signature de l'organisation, liste blanche de plugins | `internal/plugins/signing`, `catalog`, `installer` |
| **Audit et conformité** | Export du journal vers un SIEM, journal centralisé infalsifiable, durées de rétention, gel légal, rapports | Journal existant |
| **Protection des données** | Règles DLP (masquer ou bloquer secrets et données personnelles avant un modèle cloud), classification imposant un modèle local, clés de chiffrement gérées par le client | Contamination configurable (ADR 0048) |
| **Collaboration** | Projets partagés, bases de connaissances partagées, bibliothèque commune de skills et de profils d'agents, approbation à quatre yeux | Projets (E30), skills (ADR 0017), profils (ADR 0063) |
| **Coûts** | Clés fournisseur de l'organisation, budgets et quotas par personne ou équipe, rapports d'usage | Fonction `costs` (ADR 0060) |
| **Exploitation** | Marque blanche, paquet hors ligne (air-gapped), versions à support long, support avec SLA | — |

**Par quoi commencer :** SSO + SCIM, politique gérée par l'organisation, export
d'audit, registre privé de plugins. Ce sont les demandes classiques d'un
acheteur entreprise et elles prolongent le positionnement « sécurisé par
construction ».

**Connecteurs (Microsoft 365, Slack, Salesforce…) :** je déconseille de les
mettre dans `ee/`. Un connecteur payant frustre l'utilisateur seul ; mieux vaut
des plugins, et ne réserver à l'offre Entreprise que les variantes « consentement
administrateur à l'échelle du domaine ».

### Deux conflits avec des décisions existantes

- **Politique gérée par l'organisation.** Les spécifications disent que « seul
  l'utilisateur décide » de ce qui est automatique ou interdit, règle « non
  négociable ». Il faudra un nouvel ADR. Piste : l'organisation peut seulement
  **restreindre**, jamais rendre un outil automatique, et l'utilisateur voit
  toujours ce qui lui est imposé.
- **Clés fournisseur de l'organisation.** L'ADR 0045 (encore « proposed »)
  dit que le serveur officiel ne stocke aucune clé API utilisateur. Une clé
  d'organisation sur un serveur auto-hébergé reste compatible ; sur le serveur
  officiel, non.

## 6. Mise en place, plus tard (rien n'est fait maintenant)

1. Relecture par un juriste : licence commerciale, CLA, et le fait que le
   titulaire soit une EURL.
2. Scan des licences des dépendances Go et npm. Les dépendances directes
   semblent toutes permissives, mais je ne l'ai pas vérifié une par une.
3. `LICENSE` à la racine (préambule + exception + AGPLv3 + licence
   commerciale), `LICENSE` MIT dans `pkg/sdk`, `sdk-ts`, `examples/plugins`,
   `TRADEMARK.md`, `CLA.md`.
4. Nouvel ADR (ligne dans `docs/adr/README.md` + entrée dans la sidebar
   VitePress), section licence dans `README.md` et `contributing.md`.
5. Règles depguard et ESLint pour la frontière `ee/` : c'est un durcissement,
   pas un assouplissement.
6. Landing page : « Open source » reste exact pour le cœur ; passer à
   « open core » le jour où la première fonctionnalité `ee/` sort.

## Vérification

Aucun changement dans le dépôt, donc rien à tester. À la mise en place :
`task check` vert, `task docs:build` sans lien mort, et le job CI « compile
sans `ee/` ».
