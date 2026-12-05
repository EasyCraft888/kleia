# Configuration

Les réglages de Kleia sont dans un fichier `config.yaml`, dans le dossier de
configuration de votre système :

| Système | Dossier |
| --- | --- |
| macOS | `~/Library/Application Support/Kleia` |
| Windows | `%AppData%\Kleia` |
| Linux | `~/.config/Kleia` |

Kleia détecte les modifications du fichier pendant qu'elle tourne. Si le
fichier est invalide, elle démarre en **mode sûr** : aucun fournisseur, aucun
dossier autorisé, les règles de validation prudentes par défaut, et un message
indique l'erreur.

Un réglage qu'une version plus récente de Kleia n'utilise plus n'est pas une
erreur : Kleia l'ignore, le retire du fichier, et une notification nomme ce
qu'elle a retiré.

## Fournisseurs de modèles

```yaml
default_model: claude-opus-5-5
providers:
  - id: anthropic
    kind: anthropic
    api_key: provider/anthropic
    models: [claude-opus-5-5]
  - id: openai
    kind: openai
    base_url: https://api.openai.com/v1
    api_key: provider/openai
    models: [gpt-4o]
  - id: lmstudio
    kind: openai
    base_url: http://localhost:1234/v1
  - id: ollama
    kind: openai
    base_url: http://localhost:11434/v1
    local: true
```

- `kind: anthropic` pour Claude, `kind: openai` pour OpenAI, OpenRouter,
  LM Studio et Ollama (avec `base_url`).
- `api_key` n'est **pas** la clé : c'est une référence vers le coffre-fort de
  votre système (Trousseau sur macOS, Gestionnaire d'identifiants sur Windows,
  Secret Service sur Linux). Kleia refuse une clé écrite en clair.
- À défaut, la clé peut venir d'une variable d'environnement dérivée de la
  référence : `provider/anthropic` devient `KLEIA_SECRET_PROVIDER_ANTHROPIC`.
- `default_model` vaut `fournisseur/modèle` (ou un nom de modèle). Sans lui,
  une nouvelle conversation prend le premier modèle listé sous `models`, dans
  l'ordre des fournisseurs ; le modèle Claude par défaut ne sert que si aucun
  fournisseur ne liste de modèle et qu'Anthropic a une clé. Une conversation
  dont le modèle n'est plus proposé (fournisseur retiré, modèle décoché)
  continue avec le modèle par défaut.

### Test de connexion et suppression de la clé

Le test de connexion demande au serveur du fournisseur les modèles qu'il
propose : aucun modèle n'est sollicité, aucun jeton n'est dépensé. Dans
**Réglages › Fournisseurs et modèles**, la carte d'un fournisseur affiche le
résultat de son dernier test et son heure ; un test en échec en donne la
cause :

- le fournisseur a refusé la clé, ou aucune clé n'est enregistrée ;
- le serveur est injoignable (arrêté, hôte inconnu, pas de réseau), ou n'a
  rien envoyé à temps ;
- le serveur répond mais ne connaît pas son adresse (un mauvais chemin,
  comme un `/v1` manquant), ou un modèle que vous avez coché n'est pas
  proposé par le serveur : vérifiez l'adresse, ou décochez le modèle ;
- toute autre cause, avec le message du fournisseur dans le journal de
  l'application.

Enregistrer une clé la teste : une notification confirme l'enregistrement
avec le résultat du test. Une clé refusée est tout de même enregistrée, pour
que vous puissiez la vérifier et la remplacer.

**Supprimer**, à côté d'une clé enregistrée, la retire du trousseau du
système après confirmation. Le fournisseur garde ses modèles cochés ; tant
que vous n'enregistrez pas de nouvelle clé, une conversation qui l'utilise
signale que la clé est refusée. Une clé qui vient d'une variable
d'environnement `KLEIA_SECRET_…` n'est pas dans le trousseau : elle ne peut
pas être supprimée ici.

### Images et documents PDF lus par un modèle

Kleia sait quels modèles lisent eux-mêmes les images et les documents PDF :
les modèles Claude le font, et LM Studio, Ollama et OpenRouter l'indiquent à
Kleia pour chacun de leurs modèles. Certains serveurs ne disent rien (l'API
OpenAI, par exemple) : Kleia suppose alors que le modèle ne lit ni l'un ni
l'autre. Déclarez ce que lisent les modèles d'un tel fournisseur avec
`native_attachments` :

```yaml
  - id: openai
    kind: openai
    base_url: https://api.openai.com/v1
    api_key: provider/openai
    models: [gpt-4o]
    native_attachments: [image, pdf]   # ou [] pour aucun
```

Ce réglage s'applique à tous les modèles du fournisseur et remplace ce que
rapporte le serveur. Une image envoyée à un modèle qui ne sait pas lire les
images est refusée, et rien n'est envoyé. Si vous basculez vers un tel modèle
une conversation qui contient des images, Kleia vous le signale une fois : le
modèle reçoit alors les noms des images précédentes, pas les images
elles-mêmes.

## Règles de validation

```yaml
permissions:
  - pattern: "files.*"
    level: auto
  - pattern: files.delete
    level: confirm
```

`level` vaut `auto`, `confirm` ou `forbidden`. Voir
[Valider les actions](validation.md).

### Contraintes

Une règle peut borner ce que son outil touche à son niveau, avec
`constraints` :

```yaml
permissions:
  - pattern: "files.*"
    level: auto
    constraints:
      folders: ["~/Projects"]
  - pattern: email.send
    level: confirm
    constraints:
      accounts: [work]
      recipients: ["@example.org", "bob@friends.net"]
      outside: forbidden
```

- `folders` : pour les outils de fichiers, et pour les pièces jointes
  d'`email.send`, chaque chemin de l'action doit être l'un de ces dossiers
  ou s'y trouver (`~/Projects-old` n'est pas dans
  `~/Projects`). Les dossiers sont absolus ; `~` est votre dossier personnel,
  enregistré développé. Ils restreignent les
  [dossiers autorisés](#dossiers-autorises), sans jamais les remplacer.
- `accounts` : pour les outils d'email, les identifiants des comptes qu'ils
  peuvent utiliser.
- `recipients` : pour `email.send`, chaque destinataire (à, cc, cci) doit
  être l'une de ces adresses, ou appartenir à un `@domaine` indiqué (pas à
  ses sous-domaines). La casse ne compte pas.
- `domains` : pour `artifact.fetch`, les données qu'une
  [page](artifacts.md#une-page-qui-lit-des-donnees) lit : le site doit être
  l'un de ces domaines ou un sous-domaine (`example.com` couvre
  `api.example.com`) ; une adresse IP ne couvre qu'elle-même. Un domaine
  partagé par de nombreux sites, comme `com`, `co.uk` ou `github.io`, est
  refusé ; `user.github.io` convient, et ne couvre pas `other.github.io`. Le
  « ne plus demander » de la visionneuse ajoute un domaine ici.
- `outside` : ce que devient une action hors des contraintes : `confirm`
  (par défaut) vous la demande, `forbidden` la refuse. Une action hors des
  contraintes ne s'exécute jamais sans votre accord : vous l'approuvez, ou
  vous avez approuvé cet outil « Pour cette session » dans la conversation,
  ou vous lui faites confiance même contaminée dans ces limites.

Une contrainte ne s'applique qu'aux outils qu'elle concerne : `recipients`
sur `email.*` ne change rien à `email.list`. Une règle interdite ne prend
pas de contraintes. Des contraintes invalides (un dossier relatif, une liste
vide, un `outside` à `auto`) sont refusées à la lecture du fichier ou à
l'enregistrement des réglages.

Les contraintes bornent les outils de fichiers et d'email, pas la
[recherche sémantique](semantic-search.md) (`knowledge.search`) : elle
renvoie des passages de fichiers et d'emails déjà indexés, d'où qu'ils
viennent. Pour limiter la recherche d'une conversation à certains dossiers
ou comptes, choisissez-lui une portée de recherche.

Dans **Réglages › Permissions**, **Contraintes** sur la ligne d'une règle
ouvre ses contraintes : **Choisir un dossier…** ouvre le sélecteur de
dossiers de votre système, **Comptes e-mail** liste vos comptes configurés à
cocher, **Destinataires** prend une adresse (`nom@exemple.fr`) ou un domaine
(`@exemple.fr`), **Domaines** prend un domaine (`example.com`), et **En dehors de ces contraintes** choisit **À confirmer**
ou **Interdit** (une règle à **À confirmer** demande déjà : elle ne propose
qu'**Interdit**). Seuls les types qui peuvent borner les outils installés de
la règle sont proposés (dossiers pour `files.*`, comptes, destinataires et
dossiers pour `email.send`, domaines pour `artifact.fetch`) ; une règle dont les outils n'en ont aucun, ou
une règle interdite, n'a pas de **Contraintes**. Pour une règle sur
plusieurs sortes d'outils, comme `*`, l'éditeur prévient qu'un outil n'est
borné que par les types qu'il a : une contrainte de dossiers ne borne pas
`email.list`, une contrainte de comptes ne borne pas les outils de fichiers.
Retirer la dernière entrée retire les contraintes.

### Permissions dédiées des conversations contaminées

```yaml
contaminated_grants:
  - tool: files.write
  - tool: email.send
    constraints:
      recipients: ["@example.org"]
```

Les outils qui s'exécutent sans demander même dans une conversation
contenant du [contenu externe](validation.md#dans-une-conversation-avec-du-contenu-externe), dans toutes les
conversations. `tool` est un nom d'outil exact, jamais un motif, donné une
seule fois. `constraints` (facultatif) borne les actions couvertes, avec
`folders`, `accounts` et `recipients` comme ci-dessus, et sans `outside` :
en dehors, l'action demande comme d'habitude. Un outil interdit reste
interdit, et un outil qui demande à chaque fois continue de demander.
« Oui, toujours, même dans les conversations contaminées » enregistré dans
vos réglages par défaut ajoute une entrée ici.

## Contamination

```yaml
contamination:
  ignored_sources: [web_search, knowledge]
  exceptions: ["notion.*"]
  session_approval: false
```

Ce qui signale qu'une conversation contient du [contenu externe](external-content.md).
Sans cette section, toutes les sources la signalent, aucun outil ne fait
exception, et ses fenêtres proposent « Oui, toujours, même dans les
conversations contaminées ».

- `ignored_sources` : les sources qui ne signalent plus la conversation,
  parmi `web_search`, `web_page`, `mcp`, `email`, `calendar`, `contacts`, `knowledge`,
  `downloaded_file`, `imported_skill` et `cli` (ce qu'affiche un programme
  installé sur l'ordinateur, voir [Programmes de votre ordinateur](programs.md)).
- `exceptions` : des noms d'outils ou des motifs, comme dans les
  [règles de validation](#regles-de-validation), dont les résultats ne la
  signalent jamais.
- `session_approval: false` : une conversation contenant du contenu externe
  ne propose que « Oui, cette fois » ; les
  [permissions dédiées](#permissions-dediees-des-conversations-contaminees)
  réglées s'appliquent toujours.

## Dossiers autorisés

```yaml
allowed_folders: [~/Documents]
```

Kleia ne lit et n'écrit que dans ces dossiers. Certaines zones sensibles du
système restent interdites quoi que dise le fichier.

L'assistante peut chercher dans ces dossiers, par nom de fichier ou par
contenu, y lire des fichiers texte, créer des fichiers, déplacer ou renommer
des fichiers et des dossiers, supprimer des fichiers et des dossiers vides,
et envoyer des fichiers de ces dossiers en pièces jointes d'un email (voir
[Valider les actions](validation.md)).
Un changement des dossiers autorisés s'applique immédiatement, même dans une
conversation déjà ouverte. Un chemin extérieur à ces dossiers, ou situé dans
les propres dossiers de Kleia (configuration, données, journal), est
refusé, y compris via `..`, `~` ou un raccourci (lien symbolique) pointant
ailleurs ; l'assistante est informée de la raison. Elle ne peut ni modifier,
ni déplacer, ni supprimer un dossier qui contient les propres dossiers de
Kleia, ni un dossier autorisé lui-même. Sans dossier autorisé, elle ne peut
lire et modifier que les fichiers du
[dossier des artefacts](#dossier-des-artefacts).

L'assistante ne remplace jamais un fichier existant sauf si elle demande
explicitement à l'écraser, et un déplacement ne remplace jamais rien. Un
fichier est soit entièrement écrit, soit laissé tel qu'il était. Une
suppression est définitive (les fichiers ne vont pas à la corbeille), et un
dossier qui n'est pas vide n'est pas supprimé.

Par défaut, créer et déplacer des fichiers s'exécute sans vous demander, et
supprimer attend votre approbation dans la
[fenêtre de validation](validation.md#la-fenetre-de-validation), qui liste
chaque fichier et dossier qui disparaîtrait. Une
[règle](#regles-de-validation) de votre cru change cela : une règle sur
`files.delete`, ou sur `files.*`, remplace le comportement par défaut (avec
`files.*` réglé sur `auto`, la suppression ne demande plus rien). Dans une
conversation contenant du contenu externe, toute modification demande votre
approbation.

## Dossier des artefacts

```yaml
artifacts_folder: ~/Travail/Fait par Kleia
```

Là où arrivent les [fichiers que l'assistante crée](artifacts.md). Sans
cette ligne, c'est `Kleia` dans votre dossier Documents (sous Linux, le
dossier de `XDG_DOCUMENTS_DIR` s'il est défini), créé la première fois
qu'un fichier est créé. Il est autorisé comme les
[dossiers autorisés](#dossiers-autorises), en lecture et en écriture, sans
figurer dans leur liste. Changez-le dans **Réglages › Dossiers autorisés**,
avec **Changer…**.

## Modèle de présentation

```yaml
presentation_template: ~/Travail/Marque/Marque.potx
```

Le modèle dont partent les [présentations](artifacts.md#presentations) que
l'assistante crée, sauf si vous en nommez un autre dans la conversation :
un fichier `.pptx` ou `.potx` à vous. Sans cette ligne, les présentations
utilisent le modèle par défaut, sobre, de `python-pptx`. Choisissez-le dans
**Réglages › Dossiers autorisés**, à côté du dossier des artefacts, avec
**Choisir…** (une fenêtre de fichiers qui ne montre que les fichiers
`.pptx` et `.potx`), et retirez-le avec **Effacer**.

Le fichier doit se trouver dans l'un de vos
[dossiers autorisés](#dossiers-autorises) ou dans le dossier des artefacts :
les réglages refusent un fichier en dehors, ou qui n'est pas un `.pptx` ni
un `.potx`, et gardent le modèle que vous aviez. Le modèle est lu comme
tout autre fichier que l'assistante lit : un modèle que vous avez
téléchargé fait traiter la conversation comme ayant lu du
[contenu externe](external-content.md).

Si vous retirez ensuite le dossier autorisé qui le contient, le modèle
reste dans les réglages, avec un message disant qu'il est en dehors de vos
dossiers autorisés, mais l'assistante ne l'utilise plus : elle revient au
modèle par défaut de `python-pptx` jusqu'à ce que vous autorisiez de
nouveau le dossier ou choisissiez un autre modèle. Si le fichier est
supprimé, l'assistante apprend qu'il manque et utilise aussi le modèle par
défaut.

## Budget

```yaml
budget:
  monthly_limit: 20
  currency: EUR
```

Kleia compte les tokens de chaque échange avec un modèle, par conversation,
fournisseur et modèle, et en calcule le coût (voir
[Prix des modèles](#prix-des-modeles)). Une notification vous alerte la
première fois que le budget du mois est dépassé ; elle ne contient que les
montants.

Sans budget, ou sans `currency`, les montants sont en dollars américains
(`USD`), la devise dans laquelle les fournisseurs facturent et publient leurs
prix.

## Sous-agents

```yaml
subagents:
  max_parallel: 5
  agents:
    review: {enabled: false}
```

`max_parallel` est le nombre de [sous-agents](sub-agents.md) qui travaillent
en même temps dans une conversation, de 1 à 8 ; 3 quand il est absent. Un
nouveau nombre s'applique dès la prochaine délégation de l'assistante. Un
nombre hors de 1 à 8 rend le fichier invalide, et Kleia démarre en mode sans
échec.

`agents` garde les interrupteurs des agents ([standard](sub-agents.md#desactiver-un-agent)
ou [les vôtres](sub-agents.md#vos-propres-agents)) que vous avez désactivés : un agent qui n'y figure pas est activé. Kleia n'y
écrit que les agents désactivés, et omet la section quand rien ne diffère
des valeurs par défaut. Un nom qui n'est pas un agent du catalogue est gardé
tel quel et ne change rien ; un nom qui n'est pas un nom d'agent valide
(lettres minuscules, chiffres et tirets, 32 caractères au plus) rend le
fichier invalide. Renommer [l'un de vos agents](sub-agents.md#vos-propres-agents)
déplace son interrupteur ; le supprimer retire son interrupteur.

### Les fichiers de vos agents

Vos propres agents ne sont pas dans `config.yaml` : chacun est un fichier,
`agents/<nom>.md` dans le même dossier de configuration (par exemple
`~/Library/Application Support/Kleia/agents/weekly-digest.md` sur macOS),
lisible par vous seul. Le fichier est au format d'un agent standard : un
en-tête, puis les instructions.

```markdown
---
name: weekly-digest
description: Writes the weekly digest of your notes.
tools: [notes.read, web.search]
model: openai/gpt-4o   # facultatif : le modèle de la conversation s'il est absent
---
You are the digest agent. List what changed in the notes this week.
```

Le nom dans le fichier doit être celui du fichier. Une modification faite
avec un éditeur de texte compte dès votre prochain message ; un fichier que
Kleia ne peut pas lire est listé dans **Réglages › Sous-agents** avec sa
raison, et n'est jamais proposé à l'assistante.

## Prix des modèles

Kleia prend le coût de chaque appel au modèle à la première source qui le
connaît :

1. **Un modèle local** ne coûte rien : un fournisseur joint par `localhost`
   l'est automatiquement ; pour un serveur de votre réseau, ajoutez
   `local: true` au fournisseur. Ses tokens restent comptés.
2. **Le montant annoncé par le fournisseur** : OpenRouter envoie ce qu'il a
   facturé avec chaque réponse, quel que soit le modèle. Avec votre propre
   clé (BYOK), la facture du fournisseur d'origine s'ajoute aux frais
   d'OpenRouter.
3. **Votre grille de prix**, `pricing` ci-dessous.
4. **Les prix publics intégrés** des API d'Anthropic et d'OpenAI (relevés sur
   leurs pages de tarifs le 24 novembre 2026), quand le fournisseur est joint
   à son adresse publique (`api.anthropic.com`, `api.openai.com`). Un modèle
   est reconnu par son nom exact ou une version datée
   (`claude-sonnet-4-5-20250929`) : une variante absente de la liste garde un
   coût inconnu plutôt qu'un coût deviné.

Sinon, l'appel est compté, mais son coût est signalé comme inconnu.

Les montants annoncés et les prix intégrés sont en dollars américains. Avec un
budget dans une autre devise, Kleia n'a pas de taux de change : seule votre
grille donne un prix à un appel, exprimé dans la devise du budget.

### Grille de prix

Les tarifs changent, et les prix intégrés sont un relevé : ajoutez une règle
pour en corriger un, ou pour donner un prix à un modèle que la liste ne couvre
pas. Les prix sont exprimés dans la devise du budget, **par million de
tokens**.

```yaml
pricing:
  - {provider: anthropic, model: "claude-opus-*", input: 5, output: 25, cache_read: 0.5, cache_write: 6.25}
  - {provider: anthropic, model: "claude-*", input: 3, output: 15}
  - {provider: "*", model: "*", input: 1, output: 2}
```

- `model` est un nom exact, un début de nom suivi de `*`, ou `*` ; la règle la
  plus précise l'emporte. Une règle de la grille l'emporte sur les prix
  intégrés.
- `cache_read` et `cache_write` donnent le prix des tokens d'entrée lus dans
  et écrits dans le cache de prompt du fournisseur ; sans eux, ces tokens
  sont facturés au tarif `input`.

## Comptes email

Le module email lit et envoie avec plusieurs comptes à la fois. Ajoutez-les
dans **Réglages › Modules › E-mails**, sous **Comptes** :

- **Ajouter un compte** ouvre un formulaire. Son **Nom** est l'identifiant du
  compte, à votre choix : lettres minuscules, chiffres et `_`, 32 caractères
  au plus ; ce que vous tapez est converti au fil de la saisie (« Greg
  Gmail » devient `greg_gmail`). Il apparaît dans vos conversations et **ne change jamais** : pour
  renommer un compte, supprimez-le puis ajoutez-le à nouveau. Les autres
  champs sont l'identifiant, le mot de passe et l'adresse email du compte,
  ainsi que ses serveurs IMAP (lecture) et SMTP (envoi), avec les ports
  habituels par défaut.
- **Dossier des envoyés** et **Le serveur enregistre les e-mails envoyés**
  déterminent où va la copie de chaque email que vous envoyez (voir
  [Copie des emails envoyés](#copie-des-emails-envoyes)).
- Le type **Gmail** lit et envoie plutôt via l'API Gmail : **Se connecter
  avec Google** dans votre navigateur, rien d'autre à saisir. L'adresse est
  celle que Google indique, affichée en lecture seule, et le compte ne peut
  être enregistré qu'une fois connecté ; **Se reconnecter** dans son
  formulaire renouvelle la connexion. La page [Gmail](gmail.md) l'explique.
- Le type **Outlook** lit et envoie via Microsoft Graph, pour un compte
  Outlook.com ou Microsoft 365 : indiquez l'**ID client** de votre propre
  application Microsoft Entra, et un **Locataire** seulement si votre
  organisation l'exige, puis **Se connecter avec Microsoft**. Il n'y a pas de
  code secret du client. La page [Outlook](outlook.md) explique comment
  inscrire l'application.
- Sur un Mac où Apple Mail est installé, le type **Apple Mail** lit et envoie
  via Mail lui-même : **Se connecter à Mail**, autorisez Kleia à contrôler
  Mail quand macOS le demande, puis choisissez l'un des comptes de Mail. Il n'y
  a rien à saisir et aucun secret. Sur Windows où Outlook classique est
  installé, le type **Outlook (classic, Windows)** fait de même via Outlook :
  **Se connecter à Outlook**, puis choisissez l'un de ses comptes. La page
  [Apple Mail et Outlook classique](mail-app.md) explique les deux.
- **Tester la connexion** vérifie le compte tel que saisi, avant de
  l'enregistrer : une ligne pour la lecture (IMAP), une pour l'envoi (SMTP).
  Cela ne stocke rien et n'envoie jamais d'email ; l'enregistrement ne
  l'exige pas.
- **Modifier** change un compte. Son nom reste tel quel ; son mot de passe est
  affiché tel qu'il est stocké dans le trousseau, et il est conservé sauf si
  vous le **Remplacez**.
- **Supprimer** demande une confirmation, puis efface le compte et son mot de
  passe du trousseau du système. Les messages de ce compte cités dans vos
  conversations ne s'ouvrent plus, même si vous ajoutez à nouveau un compte du
  même nom : c'est un nouveau compte.

Pour que l'assistante cherche par le sens dans le courrier d'un compte,
ajoutez-le à un périmètre de la
[recherche sémantique](semantic-search.md#indexer-des-e-mails) (comptes IMAP,
Gmail et Outlook ; pas ceux d'Apple Mail et d'Outlook classique).

Chaque modification atteint la boîte de réception et l'assistante
immédiatement, sans redémarrage. Ajouter un compte n'active pas le module :
utilisez l'interrupteur **Activé** de la page. Désactiver le module retire
aussitôt ses outils de l'assistante ; le réactiver les rétablit.

Les comptes sont enregistrés dans le fichier de configuration, que vous
pouvez aussi modifier à la main :

```yaml
modules:
  email:
    enabled: true
    accounts:
      work:
        kind: imap_smtp
        config:
          username: alice@example.com
          address: alice@example.com   # l'expéditeur des emails que vous envoyez
          imap:
            host: imap.example.com
            port: 993
            security: tls   # ou starttls
            sentMailbox: Sent   # où va la copie quand le serveur ne désigne aucun dossier Envoyés
          smtp:
            host: smtp.example.com
            port: 465
            security: tls   # ou starttls (souvent le port 587)
            savesSentCopy: false   # true quand le serveur garde sa propre copie (Gmail)
```

- `address` et la section `smtp` sont obligatoires : l'adresse est
  l'expéditeur de chaque email envoyé depuis le compte, et le serveur SMTP
  utilise les mêmes identifiant et mot de passe que le serveur IMAP. La
  connexion est toujours chiffrée ; il n'existe pas d'option en clair.

- Le mot de passe n'est jamais dans le fichier (un compte qui en a un est
  ignoré) : il est dans le trousseau du système sous
  `module/email/accounts/work/password`. À défaut, il peut venir de la
  variable d'environnement `KLEIA_SECRET_MODULE_EMAIL_ACCOUNTS_WORK_PASSWORD`.
- Un compte dont les réglages sont invalides est ignoré seul ; les autres
  comptes continuent de fonctionner.
- Un compte ajouté depuis les réglages porte aussi un `stamp`, écrit par
  Kleia : laissez-le tel quel. Un compte écrit à la main n'en a pas.

### Copie des emails envoyés

Une fois un email envoyé, Kleia en enregistre une copie, marquée comme lue,
dans le dossier Envoyés du compte sur le serveur IMAP : l'email tel qu'il est
parti, plus ses destinataires en Cci, que vous seul voyez.

- Le dossier Envoyés est celui que votre serveur désigne comme tel. Un
  serveur qui n'en désigne aucun reçoit le dossier nommé par `sentMailbox`
  (**Dossier des envoyés** ; `Sent` par défaut), comparé exactement, majuscules
  et accents compris. Un dossier absent n'est jamais créé.
- Certains serveurs gardent déjà une copie de ce qu'ils envoient. Gmail le
  fait : réglez `savesSentCopy: true` (**Le serveur enregistre les e-mails
  envoyés**), sinon chaque email apparaît deux fois dans vos envoyés. Un
  compte de type **Gmail**, **Outlook**, **Apple Mail** ou **Outlook (classic,
  Windows)** n'a besoin de rien : Kleia n'en enregistre jamais de copie.

  ```yaml
  smtp:
    host: smtp.gmail.com
    port: 465
    security: tls
    savesSentCopy: true
  ```

- Si la copie ne peut pas être enregistrée (dossier absent, serveur plein ou
  injoignable), l'email est tout de même envoyé : l'assistante vous dit que la
  copie a échoué, et pourquoi.

## L'écran des réglages

**Réglages**, en bas de la barre latérale, ouvre les réglages au centre de la
fenêtre. C'est le seul endroit, avec ce fichier, où les permissions changent ;
chaque modification est enregistrée dans le fichier et s'applique
immédiatement, sauf une permission assouplie, qui ne vaut que pour les
nouvelles conversations (voir
[Réglages de la conversation](conversation.md#permissions)).

- **Général** : la langue de l'interface (système, anglais, français) et
  **Ouvrir l'assistant de configuration** (voir
  [Assistant de configuration](setup-wizard.md)).
- **Fournisseurs et modèles** : le modèle par défaut, et une carte par
  fournisseur (Anthropic, OpenAI, OpenRouter, LM Studio, Ollama). Une clé d'API
  est enregistrée dans le trousseau du système ; seule sa fin est affichée
  ensuite (`sk-ant-••••7f3a`). L'adresse part de celle, habituelle, du
  fournisseur (`http://localhost:11434/v1` pour Ollama) ; changez-la quand le
  serveur est ailleurs. Les modèles sont lus sur le serveur du fournisseur
  par son [test de connexion](#test-de-connexion-et-suppression-de-la-cle)
  (une fois la clé enregistrée, pour un fournisseur qui en demande une) :
  cochez ceux à proposer dans le sélecteur. Les modèles d'embedding sont
  écartés. Une carte sans résultat est testée à son ouverture, et **Tester**
  la teste à nouveau ; la carte affiche le résultat du dernier test et son
  heure (**Fonctionne**, **Échec** avec la cause), non conservé quand vous
  quittez Kleia. Un modèle coché que le serveur ne propose plus est marqué
  « Absent du serveur » jusqu'à ce que vous le décochiez. Les premiers
  modèles cochés deviennent le modèle par défaut quand aucun n'est choisi.
- **Permissions** : pour chaque outil ou motif, Automatique, À confirmer ou
  Interdit. La règle la plus précise l'emporte ; dans une conversation
  contenant du contenu externe, toute action qui modifie quelque chose ou sort
  de votre machine demande une validation, quelle que soit la règle (voir
  [Contenu externe](external-content.md)). Sous les règles, **Même
  contaminée** liste les outils auxquels vous faites confiance même là, à
  ajouter ou révoquer (voir
  [Permissions dédiées](#permissions-dediees-des-conversations-contaminees)).
- **Contamination** : quelles sources signalent qu'une conversation contient
  du contenu externe, les outils qui ne le font jamais, et si « Oui,
  toujours, même dans les conversations contaminées » y est proposé ; voir
  [Contamination](#contamination).
- **Dossiers autorisés**, **Notifications**, **Budget** : les mêmes réglages
  que dans le fichier ci-dessous.
- **Transcription** : qui transcrit les enregistrements que vous joignez et
  votre dictée ; voir [Transcription](#transcription).
- **Sous-agents** : le nombre de sous-agents qui travaillent à la fois dans
  une conversation, de 1 à 8, l'interrupteur de chaque agent, et vos propres
  agents ; voir [Sous-agents](#sous-agents) et
  [Vos propres agents](sub-agents.md#vos-propres-agents).
- **Serveurs MCP** : les serveurs MCP qui donnent plus d'outils à
  l'assistante, leur état et leurs outils ; voir [Serveurs MCP](mcp.md).
- **Documents** : si la boîte à outils Kleia lit le texte de vos fichiers
  PDF, Office et de vos images ; sans elle, Kleia ne lit un PDF ou une image
  qu’à travers un modèle qui l’accepte en pièce jointe. Voir
  [Documents](documents.md).
- **Boîte à outils Kleia** : l'adresse de la boîte à outils que vous faites
  tourner, si elle répond, et les capacités qui l'utilisent ; voir
  [Boîte à outils Kleia](#boite-a-outils-kleia).
- **Modèle léger** : le modèle rapide et peu coûteux des petits plus, et
  leurs interrupteurs ; voir [Modèle léger](#modele-leger).
- **Modules** : une page par module, générée à partir de
  ce que le module déclare : une ligne par réglage avec son type (« nombre ·
  jours », « secret · trousseau »…). Les erreurs s'affichent sous le champ
  pendant la saisie, et de nouveau si l'enregistrement est refusé. Un secret
  est enregistré dans le trousseau du système, jamais dans le fichier ;
  **Remplacer** le change. Un module avec des comptes les liste sous ses
  réglages, pour les ajouter, les modifier, les tester et les supprimer (voir
  [Comptes email](#comptes-email)). La page **Mémoire** liste aussi les
  souvenirs que Kleia a enregistrés, pour les supprimer (voir
  [Mémoire](memory.md)). Les modules **GitHub CLI**, **pandoc** et **Bash**
  lancent des programmes installés sur votre ordinateur, avec vos droits :
  leur page l'indique, ainsi que si chaque programme est installé (voir
  [Programmes de votre ordinateur](programs.md)). Désactiver un module
  retire aussitôt ses outils de l'assistante.

## Langue de l'interface

Kleia est disponible en anglais et en français. Elle suit la langue de votre
système ; pour en choisir une autre, indiquez-la dans le fichier :

```yaml
language: fr   # ou en ; supprimez la ligne pour suivre le système
```

## Modèle léger

Un modèle rapide et peu coûteux écrit les petits plus : la suggestion de
votre prochain message, les titres de vos conversations et le résumé d'une
commande à confirmer. Ils ne sont jamais nécessaires pour finir une tâche :
quand le modèle léger ne répond pas à temps ou échoue, ils ne s'affichent
simplement pas, et Kleia ne demande jamais à un autre modèle à sa place.

**Réglages › Modèle léger** le choisit. **Fournisseur** propose la
[boîte à outils Kleia](#boite-a-outils-kleia) quand elle fournit un modèle
léger, et les fournisseurs de **Fournisseurs de modèles**, avec un
**Modèle** à saisir (un petit : `qwen3-4b`, `gpt-4o-mini`…). Quand vous ne
choisissez rien et qu'une capacité utilise déjà une boîte à outils qui
fournit un modèle léger, c'est le sien qui sert ; sinon il n'y a pas de
modèle léger, et les petits plus restent désactivés tant que vous n'en
choisissez pas un.

Chaque petit plus a son interrupteur, avec ce qu'il envoie au modèle léger :

- **Suggérer mon prochain message** : le dernier message et la dernière
  réponse de la conversation ;
- **Donner un titre à mes conversations** : le premier message et la
  première réponse d'une conversation ;
- **Résumer les commandes à confirmer** : la commande à confirmer (voir
  [Valider les actions](validation.md#le-resume-d-un-script)).

Activer un petit plus vaut consentement à envoyer cela au modèle léger,
même s'il est en ligne et que la conversation tourne sur un modèle local. Un
interrupteur que vous n'avez jamais touché suit la situation : activé avec
le modèle léger de la boîte à outils, désactivé sinon. Un interrupteur que
vous avez réglé le reste quand la boîte à outils arrive ou s'en va. Chaque
appel est court (environ 2 000 tokens en entrée, 150 en sortie) et son coût
est compté avec vos autres coûts, hors de toute conversation.

Le fichier ne garde que ce que vous avez choisi :

```yaml
light_model:
  provider: lmstudio    # kleia_toolkit, ou un fournisseur de la section providers
  model: qwen3-4b       # aucun pour la boîte à outils Kleia
  suggestions: true     # un interrupteur n'est écrit que s'il diffère de la situation
  titles: false
```

Un `provider` qui n'est ni la boîte à outils Kleia ni un fournisseur du
fichier est signalé quand Kleia lit le fichier.

## Limites des pièces jointes

Les fichiers que vous joignez à un message sont copiés dans le dossier de
données de Kleia, de sorte que la conversation les conserve même si vous
déplacez ou modifiez l'original. Ces limites s'appliquent, chacune avec une
valeur par défaut :

```yaml
attachments:
  max_file_mb: 32      # taille d'un fichier, en Mo (défaut 32)
  max_files: 10        # fichiers par message (défaut 10)
  max_message_mb: 64   # tous les fichiers d'un message ensemble, en Mo (défaut 64)
  max_text_kb: 200     # texte d'un fichier envoyé au modèle, en Ko (défaut 200)
  paste_text_chars: 5000  # un texte collé plus long est joint comme fichier (défaut 5000)
  max_pdf_pages: 500   # pages d'un PDF (défaut 500)
  max_sheet_rows: 1000 # lignes d'une feuille de tableur envoyées au modèle (défaut 1000)
  max_audio_minutes: 60 # durée d'un enregistrement ou d'une vidéo transcrits, en minutes (défaut 60) ; limite aussi une dictée
```

Un Mo vaut ici 1 048 576 octets (1024 × 1024), et Kleia affiche les limites
dans la même unité. Omettez une ligne pour garder sa valeur par défaut. Un
fichier ou un message qui dépasse une limite est refusé, et Kleia vous dit
laquelle a été dépassée. La limite de texte (`max_text_kb`, un Ko valant
1 024 octets) est la plus grande quantité de texte d'un fichier que Kleia
envoie au modèle, comptée une fois le fichier lu comme du texte ; elle est
abaissée pour un modèle qui ne peut pas lire autant d'un coup (la moitié de ce
qu'il lit en une requête). Un fichier texte qui la dépasse n'est pas refusé :
vous choisissez de l'envoyer tronqué ou résumé, ou de le retirer (voir
[Écrire à l'assistante](interface.md#ecrire-a-l-assistante)). Un texte que vous
collez dans le champ et qui dépasse `paste_text_chars` caractères est joint
comme fichier texte au lieu de remplir le champ (voir
[Écrire à l'assistante](interface.md#ecrire-a-l-assistante)). Un PDF de plus de
`max_pdf_pages` pages est refusé quand vous le joignez ; la limite de texte
s'applique au texte que Kleia extrait d'un PDF pour un modèle qui ne lit pas
lui-même les PDF, et au texte d'un document bureautique. Une feuille de
tableur de plus de `max_sheet_rows` lignes n'est pas refusée : le modèle lit sa
ligne d'en-tête et ses premières lignes, et est informé que le reste manque ;
la pastille et la carte du fichier indiquent quelles feuilles ont été
tronquées. Une feuille trop grande pour que Kleia puisse la lire du tout, au-delà
d'environ un demi-million de cellules (par exemple 40 000 lignes de 15
colonnes), est refusée quand vous la joignez, quoi que dise `max_sheet_rows` :
exportez la partie dont vous avez besoin vers un fichier plus petit. Un
enregistrement ou une vidéo plus long que `max_audio_minutes` est refusé quand
Kleia le transcrit, avec la limite ; pour une vidéo, seul son son est
transcrit, et la limite de taille par fichier s'applique comme à tout fichier.
La même limite borne aussi une dictée : l'enregistrement s'arrête de lui-même
quand il l'atteint (voir
[Écrire à l'assistante](interface.md#ecrire-a-l-assistante)). Kleia reconnaît un
fichier à son contenu, non à son nom : renommer un fichier ne change pas la
façon dont il est lu. Supprimer une conversation supprime les copies de ses
fichiers qu'aucune autre conversation n'utilise.

## Transcription

Kleia ne transcrit pas la parole par lui-même : les enregistrements que vous
joignez et votre dictée sont transcrits par le fournisseur que vous
choisissez, la [boîte à outils Kleia](toolkit.md) ou un tiers (un modèle de
transcription compatible OpenAI). Tant que vous n'en avez pas choisi, rien
n'est transcrit : un enregistrement joint et une dictée indiquent « Aucun
fournisseur de transcription n'est choisi » et renvoient à **Réglages ›
Transcription**, et aucun son n'est envoyé nulle part. La section
`transcription` règle ce choix :

```yaml
transcription:
  language: fr        # code ISO 639-1 de la parole ; omettez-le pour la détecter
  # Sans fournisseur : rien n'est transcrit (par défaut).
  provider: openai    # kleia_toolkit, ou un fournisseur compatible OpenAI de la section providers
  model: whisper-1
  max_upload_mib: 25  # la limite d'envoi du fournisseur, en Mio (25 par défaut)
  consented_at: 2026-11-26T09:00:00Z  # écrit par Kleia : quand vous avez accepté d'envoyer vos enregistrements
  consented_to: https://api.openai.com/v1  # écrit par Kleia : l'adresse que vous avez acceptée
```

Une `language` qui n'est pas un code ISO 639-1 à deux lettres est signalée
quand Kleia lit le fichier. Une clé `model_size` laissée par une version
précédente est ignorée, et retirée la prochaine fois que Kleia enregistre le
fichier.

La section **Transcription** des réglages fait le même choix : un seul choix
pour les enregistrements que vous joignez et pour la dictée. **Fournisseur**
propose « Aucun » et les fournisseurs compatibles OpenAI de **Fournisseurs et
modèles** ; avec « Aucun », la section indique que rien n'est transcrit.
Choisissez un fournisseur, saisissez son modèle de
transcription (`whisper-1`, `gpt-4o-transcribe`…) et cliquez sur
**Enregistrer**. Le changement s'applique tout de suite, sans redémarrer : le
prochain enregistrement et la prochaine dictée vont au nouveau choix. Un
**Langue** règle la langue de la parole, ou la détecte (**Détecter
automatiquement**, par défaut) ; c'est la clé `language` ci-dessus. Un
fournisseur choisi avec lequel Kleia ne peut pas transcrire (retiré des
fournisseurs, plus compatible OpenAI, ou qui demande à nouveau votre accord)
reste affiché dans **Fournisseur**, marqué « (indisponible) », avec un avis, et
rien n'est transcrit tant que vous n'avez pas choisi à nouveau.

Quand le son quitte cet ordinateur, Kleia demande d'abord (« Envoyer vos
enregistrements à openai ? ») et garde avec le choix la date de votre accord et
l'adresse pour laquelle vous l'avez donné (`consented_at`, `consented_to`). Un
accord ne vaut que pour cette adresse : un choix écrit à la main sans accord,
ou un fournisseur dont l'adresse a changé depuis, est refusé avec « Kleia a
besoin de votre accord avant d'envoyer des enregistrements à openai » tant que
vous ne l'avez pas choisi à nouveau.
Il ne demande rien pour un fournisseur dont l'adresse est sur cet ordinateur
(`localhost`, `127.0.0.1`, `::1`) ou que vous avez marqué `trusted: true` dans
la section providers (un serveur à vous sur votre réseau) ; `local: true` dit
seulement que le fournisseur ne coûte rien, et l'accord est quand même demandé.

La section indique aussi si Kleia a trouvé **ffmpeg** sur votre système
(installez-le avec votre gestionnaire de paquets, par exemple
`brew install ffmpeg`). Avec lui, Kleia n'envoie que le son : une vidéo est
d'abord réduite à son son, et un long enregistrement est découpé en morceaux
envoyés l'un après l'autre ; l'image d'une vidéo ne quitte donc jamais votre
ordinateur. Sans lui, un enregistrement que le fournisseur accepte est envoyé
tel quel, vidéo comprise, et celui qui dépasse `max_upload_mib` (25 Mio par
défaut) est refusé, avec la limite.

`provider: kleia_toolkit` envoie les enregistrements à la boîte à outils Kleia
que vous faites tourner, à son adresse (`http://127.0.0.1:8765` par défaut,
voir [Boîte à outils Kleia](#boite-a-outils-kleia)), sur le modèle que choisit
son serveur (un `model` donné avec elle est ignoré), avec la clé de la boîte à outils quand elle en a une.
Elle ne demande pas votre accord sur cet ordinateur, et reçoit les longs
enregistrements entiers, jamais découpés, quel que soit `max_upload_mib` ;
c'est sa propre limite de taille qui s'applique (256 Mio par défaut, réglée
côté boîte à outils). Avec ffmpeg, seul le son d'une vidéo est envoyé, en
FLAC (voir [Boîte à outils auto-hébergée](toolkit.md#l-utiliser-dans-kleia)).
Dans la section **Transcription**, **Fournisseur** la propose sous le nom
**Boîte à outils Kleia**, sans champ **Modèle** : le modèle se règle côté
boîte à outils (voir
[Boîte à outils auto-hébergée](toolkit.md#modele-de-transcription)). Sur un autre ordinateur, sans confiance, Kleia demande le
même accord que pour tout fournisseur, valable pour l'adresse de la boîte à
outils (`consented_to` est cette adresse, `https://toolkit.example.com`).

## Boîte à outils Kleia

La boîte à outils Kleia est la pile que vous faites tourner avec Docker,
sur cet ordinateur ou sur un serveur à vous (voir
[Boîte à outils auto-hébergée](toolkit.md)) : elle transcrit, lit les
documents, calcule les embeddings de la recherche sémantique et peut
héberger son index. La section `toolkit` est son adresse :

```yaml
toolkit:
  url: http://127.0.0.1:8765  # la valeur par défaut ; omettez la section pour la garder
  trusted: false              # true : une boîte à outils de votre réseau, aucun accord demandé
  api_key: provider/kleia_toolkit/e32cfd30fa1f3adc # écrit par les réglages, une par hôte : la clé est dans le trousseau du système
  api_key_for: https://toolkit.example.com         # l'adresse pour laquelle la clé a été enregistrée
```

La section **Boîte à outils Kleia** des réglages fait le même choix :
**Adresse** (vide : `http://127.0.0.1:8765`, la boîte à outils sur cet
ordinateur) et **Boîte à outils de confiance**, puis **Enregistrer**. Une
adresse qui n'est pas en http ou https est refusée. La section dit si la
boîte à outils répond (« La boîte à outils répond. », ou « La boîte à
outils ne répond pas ») ; elle s'affiche et enregistre tout de suite,
qu'elle tourne ou non. Elle nomme aussi les capacités qui l'utilisent :
chacune la choisit dans sa propre section, **Transcription**,
**Documents** (« Utiliser la boîte à outils Kleia », voir
[Documents](documents.md)) et **Recherche sémantique** (ses embeddings et
son index, nommés une fois).

Une boîte à outils peut demander une **clé d’API** (le
`KLEIA_TOOLKIT_API_KEY` avec lequel elle a été lancée). Saisissez-la dans
**Clé d’API** et **Enregistrer** : Kleia la garde dans le trousseau du
système, jamais dans le fichier, pour cette adresse seulement, et l'envoie
à chaque appel à la boîte à outils. Une fois enregistrée, le champ reste
vide et la section dit « Une clé est enregistrée pour cette adresse » ;
**Effacer la clé** la supprime. Enregistrer une autre adresse supprime
aussi la clé, sauf si vous en saisissez une nouvelle dans le même
enregistrement. Une clé passe par `https://`, ou par `http://` vers cet
ordinateur seulement (`127.0.0.1`, `::1`, `localhost`) : avec une autre
adresse en `http://`, l'enregistrement est refusé avec « Utilisez https://
pour envoyer une clé d’API » sous l'adresse, même pour une boîte à outils
de confiance. Sans clé, `http://` fonctionne partout.

L'état de la section est l'un des quatre, vérifiés dans cet ordre : la
boîte à outils ne répond pas ; elle n'est plus à jour (« Votre boîte à
outils Kleia n’est plus à jour : mettez-la à jour. »,
avec la version de la boîte à outils, la révision d'API que demande cette
version de Kleia, et un lien vers
[Mettre à jour la boîte à outils](toolkit.md#mettre-a-jour-la-boite-a-outils)) ;
elle répond mais a refusé la clé (« La boîte à outils répond mais a refusé
la clé ») : saisissez la bonne clé et enregistrez ; ou elle répond (« La
boîte à outils répond. »). Une capacité qui appelle une boîte à outils
refusant la clé échoue avec « Le fournisseur a refusé la clé d'API. » ;
une qui appelle une boîte à outils qui n'est plus à jour échoue avec ce
même message, suivi de liens vers **Réglages › Boîte à outils Kleia** et
vers [Mettre à jour la boîte à outils](toolkit.md#mettre-a-jour-la-boite-a-outils),
et rien ne lui est envoyé.

Une adresse sur un autre ordinateur, non marquée de confiance, signifie que
ce que traitent ces capacités quitte cet ordinateur : Kleia demande d'abord,
une fois pour toutes (« Envoyer votre contenu à toolkit.example.com ? »), et
garde la date de votre accord avec chaque choix. Une nouvelle adresse retire
les accords donnés pour la précédente ; Kleia n'envoie alors rien à une
boîte à outils sur un autre ordinateur tant que vous n'avez pas de nouveau
donné votre accord, même si le fichier a été modifié à la main :
l'indexation s'arrête avec « Kleia a besoin de votre accord avant d'envoyer
vos fichiers à la boîte à outils Kleia ».

## Recherche sémantique

La section `knowledge` liste ce que Kleia indexe pour la recherche par le sens,
dans des **périmètres** nommés, et quel moteur calcule les embeddings. Rien
n'est indexé tant que vous n'ajoutez pas de source.

```yaml
knowledge:
  default_scope: default  # le périmètre où cherche l'assistant ; il ne peut pas être supprimé
  scopes:
    - id: default  # écrit par Kleia, ne change jamais
      name: Default  # le vôtre
      sources:
        - kind: file
          ref: /Users/me/Notes  # un chemin absolu, fichier ou dossier
          exclude:
            - {dimension: path, value: /Users/me/Notes/private}  # un fichier ou un dossier à l'intérieur
        - kind: file
          ref: /Users/me/plan.md
    - id: 3f9a1c2b7d4e
      name: Travail
      sources:
        - {kind: file, ref: /Users/me/Projects}
  # Sans embedder (par défaut) : la recherche sémantique est désactivée tant que vous n'en choisissez pas.
  embedder:
    provider: openai
    model: text-embedding-3-small
    dimensions: 1536
    consented_at: 2026-11-26T09:00:00Z  # écrit par Kleia : quand vous avez accepté d'envoyer vos fichiers à un fournisseur distant
  # Sans store : l'index sur cet ordinateur (par défaut). L'autre stockage
  # est l'index de la boîte à outils Kleia, plus bas.
  max_document_mib: 32  # le plus gros document PDF ou Office indexé (32 par défaut)
  max_extracted_text_mib: 4  # le plus de texte lu dans un document (4 par défaut)
```

Ce qui est indexé est la réunion des sources de tous les périmètres, chaque
fichier une seule fois ; un périmètre limite seulement ce qu'une recherche
trouve. Un fichier exclu d'un périmètre et gardé par un autre est indexé. Un
fichier écrit avant les périmètres, avec une liste `sources: [...]`, est lu
comme le périmètre « Default » qui contient ces chemins, sans rien
réindexer ; Kleia le réécrit en périmètres à la prochaine modification.

Un `idle_seconds` laissé par une version précédente de Kleia est ignoré, et
retiré la prochaine fois que Kleia enregistre le fichier.

Pour calculer les embeddings avec la boîte à outils Kleia, nommez-la comme
fournisseur et omettez le modèle : Kleia demande à la passerelle de la
boîte à outils, à l'adresse de [Boîte à outils Kleia](#boite-a-outils-kleia)
et avec sa clé, les vecteurs du modèle de la boîte à outils ;
`dimensions` est la taille des vecteurs de ce modèle.

```yaml
knowledge:
  embedder:
    provider: kleia_toolkit
    dimensions: 768  # la taille des vecteurs du modèle de la boîte à outils
```

L'index vit sur cet ordinateur, sauf si vous le déplacez vers la boîte à
outils, quand sa passerelle en héberge un (le profil `qdrant`, voir [Boîte à
outils Kleia](toolkit.md#index-semantique)). Le stockage n'a alors ni adresse, ni
collection, ni clé : il utilise celles de la boîte à outils, réglées dans
[Boîte à outils Kleia](#boite-a-outils-kleia).

```yaml
knowledge:
  store:
    kind: kleia_toolkit
    consented_at: 2026-11-26T09:00:00Z  # écrit par Kleia, pour une boîte à outils sur un autre ordinateur
```

La boîte à outils garde un index par ordinateur : chaque installation de
Kleia envoie l'identifiant gardé dans son dossier de données
(`installation-id`), et l'index d'un ordinateur n'est jamais cherché depuis
un autre. Une boîte à outils sur un autre ordinateur, non marquée de
confiance, demande votre accord, retiré quand l'adresse de la boîte à
outils change ; tant qu'il n'est pas redonné, l'indexation s'arrête sur
« Kleia a besoin de votre accord avant d'envoyer vos fichiers à la boîte à
outils Kleia ». Une boîte à outils dont la passerelle n'héberge pas d'index
répond « Cette boîte à outils Kleia n'héberge pas d'index sémantique », et
rien ne part dans l'index de cet ordinateur à la place.

Sur cet ordinateur, la boîte à outils ne demande aucun accord ; sur un autre
hôte, Kleia le demande, sauf si la boîte à outils est marquée `trusted`. Si
elle ne répond pas, l'indexation s'arrête sur une erreur : vos fichiers ne
sont jamais envoyés à un autre moteur. Dans la section **Recherche
sémantique**, choisissez **Avec un fournisseur**, puis **Boîte à outils
Kleia** comme **Fournisseur** : laissez **Modèle** vide, et **Tester**
remplit la taille des vecteurs. L'adresse se règle dans
[Boîte à outils Kleia](#boite-a-outils-kleia).

Les fichiers en texte brut sont indexés (texte, Markdown, données, code
source, jusqu'à 2 Mo ; la liste est dans [Recherche
sémantique](semantic-search.md)), de même que les documents PDF et Office
(`.pdf`, `.docx`, `.xlsx`, `.pptx`, et les OpenDocument `.odt`, `.ods`,
`.odp`), lus par la boîte à outils Kleia (voir
[Documents](documents.md)) dans les limites `max_document_mib` et
`max_extracted_text_mib` : un document qui dépasse une limite n'est pas
indexé du tout. Les dossiers cachés et les propres dossiers de Kleia sont
ignorés. Un fournisseur reçoit le contenu des
fichiers indexés. Changer d'embedder réindexe tout, de même que changer de
stockage, dans le nouveau ; l'ancien est laissé tel quel. L'index de la
boîte à outils Kleia garde un index par ordinateur de lui-même.
