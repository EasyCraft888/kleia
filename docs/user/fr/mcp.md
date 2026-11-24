# Serveurs MCP

Les serveurs MCP donnent plus d'outils à l'assistante : un serveur pour votre
outil de suivi de tickets, votre agenda, une base de données… Kleia parle le
Model Context Protocol (MCP), donc n'importe quel serveur MCP peut être
branché, sans module dédié.

Un serveur est soit :

- un **programme local**, que Kleia démarre sur votre ordinateur (par exemple
  `npx -y @modelcontextprotocol/server-github`) ; il peut lire et modifier ce
  que votre compte utilisateur peut lire et modifier ;
- un **serveur distant**, joint à une adresse (`https://…`) : les arguments de
  chaque appel, et les données qu'ils contiennent, **quittent votre
  ordinateur**.

N'ajoutez que des serveurs de confiance.

## Serveurs suggérés

Sous vos serveurs, **Réglages → Serveurs MCP** suggère des serveurs connus,
prêts à ajouter :

| Serveur | Type | Ce que vous faites |
|---|---|---|
| Notion, Linear, Atlassian (Jira, Confluence), monday.com, ClickUp, Miro, Canva, Calendly, Granola, Attio, Close, Intercom, Airtable, Stripe, PayPal | serveur distant | vous connecter avec votre compte |
| Asana | serveur distant | vous connecter, avec une application à vous (voir [Votre propre client OAuth](#votre-propre-client-oauth)) |
| GitHub | serveur distant | saisir un jeton d'accès personnel |
| HubSpot | programme local | saisir un jeton d'accès d'application privée |
| Notion (local) | programme local | saisir un jeton d'intégration |
| Playwright (un navigateur web) | programme local | rien |
| Time (fuseaux horaires) | programme local | rien |

Pour un serveur auquel vous vous connectez, cliquez sur **Ajouter …**, puis
sur **Se connecter avec …** : votre navigateur ouvre sa page d'autorisation
(voir [Se connecter avec OAuth](#se-connecter-avec-oauth)). Pour les autres,
cliquez sur **Ajouter …**, collez le jeton (il est saisi masqué et enregistré
dans le trousseau du système), puis sur **Ajouter le serveur**. Kleia démarre
la version exacte du serveur avec laquelle il a été testé. Une fois ajouté,
c'est un serveur comme les autres : ses outils demandent votre validation.
**Configuration personnalisée** ouvre le formulaire complet ci-dessous,
rempli à partir de la suggestion.

Les programmes locaux ont besoin de **Node.js** (`npx`) ou de **uv** (`uvx`).
Quand Kleia ne les trouve pas, la suggestion le signale. Une application de
bureau ne voit pas toujours les programmes qu'un terminal voit : si Node.js
est installé mais introuvable, passez par **Configuration personnalisée** et
indiquez le chemin complet de `npx` (`/opt/homebrew/bin/npx`).

## Ajouter un serveur

Dans **Réglages → Serveurs MCP**, cliquez sur **Ajouter un serveur** :

1. un **Identifiant** : lettres minuscules, chiffres et `_` (`github`). Il
   préfixe les outils du serveur : son outil `search-issues` devient
   `github.search_issues` ;
2. un **Nom** facultatif, affiché dans les réglages ;
3. le **Type** : **Programme local** (une **Commande**, ses **Arguments**, un
   par ligne, et des **Variables d'environnement**) ou **Serveur distant**
   (une **Adresse** et des **En-têtes**) ;
4. cochez **Secret** sur une variable ou un en-tête qui contient un jeton ou
   une clé d'API (`GITHUB_TOKEN`, `Authorization`) : sa valeur est saisie
   masquée et enregistrée dans le trousseau du système, jamais dans le fichier
   de configuration.

Le serveur démarre immédiatement. Un programme local ne reçoit que les
variables que vous listez, plus ce dont tout programme a besoin pour
s'exécuter (`PATH`, `HOME`, la langue…) ; si la commande est introuvable,
donnez son chemin complet (`/usr/local/bin/npx`).

## Se connecter avec OAuth

Beaucoup de serveurs distants n'acceptent pas de jeton collé : vous vous y
connectez avec votre compte, comme sur leur site. Pour un tel serveur,
choisissez **Connexion OAuth** sous **Authentification** au lieu
d'**En-têtes** :

1. laissez l'**Identifiant client** vide : Kleia s'enregistre lui-même
   auprès du serveur ;
2. cliquez sur **Ajouter le serveur** : votre navigateur ouvre la page
   d'autorisation du serveur ;
3. acceptez l'accès. De retour dans Kleia, le serveur affiche **Connecté**
   et démarre.

Kleia garde la session dans le trousseau du système, jamais dans le fichier
de configuration, et la renouvelle tout seul : au prochain démarrage de
Kleia, le serveur est connecté sans ouvrir le navigateur. **Annuler la
connexion** abandonne une connexion en cours.

Quand la session expire ou que vous retirez l'accès de Kleia sur le site du
serveur, le serveur affiche **Connexion requise** et cesse d'essayer :
cliquez sur **Se connecter** dans sa carte pour vous reconnecter. **Se
déconnecter** efface la session du trousseau ; supprimer le serveur aussi.

### Votre propre client OAuth

Quelques serveurs ne laissent pas Kleia s'enregistrer (Asana, par exemple) :
la connexion l'indique alors. Créez une application sur la console
développeur du serveur, déclarez l'URI de redirection
`http://127.0.0.1:53134`, et saisissez l'**Identifiant client** et le
**Secret client** de l'application dans le formulaire. Le secret est saisi
masqué et enregistré dans le trousseau.

## État et outils

Chaque serveur affiche son état : **En marche**, **Démarrage**, **En échec**
(il n'a pas pu démarrer, ou n'a pas répondu comme un serveur MCP),
**Arrêté** (il s'est arrêté en cours d'exécution), **Connexion requise**
(voir plus haut) ou **Désactivé**, avec la raison quand il est hors service. Un serveur qui échoue ou s'arrête est
redémarré après un délai qui augmente à chaque fois (1 seconde, 2, 4… jusqu'à
une minute) ; tant qu'il est hors service, ses outils ne sont pas proposés à
l'assistante. Les autres serveurs continuent de fonctionner.

En dessous, les outils du serveur, repliés sous **Outils (n)** : cliquez pour
les déplier ou les replier. Chaque outil porte le nom que voit l'assistante. Un outil
que Kleia ne peut pas prendre en charge (ses arguments sont décrits d'une
manière que Kleia ne gère pas, ou son nom est déjà pris) est affiché avec la
raison et n'est pas proposé. Quand le serveur change sa liste d'outils, la
liste suit.

## Ce que l'assistante peut faire

Kleia ne peut vérifier ni ce que fait un serveur MCP, ni ce qu'il renvoie :

- chaque appel d'un outil MCP demande votre validation, tant que vous n'avez
  pas fixé sa règle dans **Réglages → Permissions** (par exemple `github.*`
  en Automatique, voir [Valider les actions](validation.md)) ;
- ce qu'un serveur renvoie est du contenu externe : il contamine la
  conversation, et chaque action demande alors votre validation (voir
  [Contenu externe](external-content.md)).

Les arguments sont vérifiés avant l'appel au serveur ; un appel que vous
refusez ne l'atteint jamais. Un appel qui prend trop de temps est arrêté, et
le serveur en est informé.

## Désactiver ou supprimer un serveur

Désactivez l'interrupteur d'un serveur pour l'arrêter sans l'oublier. La
corbeille le supprime, après une confirmation, et efface ses secrets du
trousseau.

## Dans le fichier de configuration

Les serveurs sont conservés dans le fichier de configuration, sans leurs
secrets :

```yaml
mcp:
  servers:
    - id: github
      name: GitHub
      transport: stdio
      command: npx
      args: [-y, "@modelcontextprotocol/server-github"]
      env:
        - name: GITHUB_TOKEN
          secret: true      # la valeur est dans le trousseau
      enabled: true
    - id: linear
      transport: http
      url: https://mcp.linear.app/mcp
      headers:
        - name: Authorization
          secret: true
    - id: notion
      transport: http
      url: https://mcp.notion.com/mcp
      auth: oauth           # la session est dans le trousseau
      # oauthClientId: …    # seulement avec votre propre client OAuth
```
