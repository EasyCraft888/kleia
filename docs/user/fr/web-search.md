# Recherche web

Avec le module Recherche web, Kleia peut chercher sur le web pendant qu'elle
travaille pour vous. Le modèle envoie une requête au moteur de recherche que
vous choisissez, [Brave Search](https://brave.com/search/api/) (par défaut),
[Tavily](https://tavily.com) ou votre propre instance
[SearXNG](https://docs.searxng.org), et reçoit en retour une liste numérotée
de résultats, chacun avec son titre, l'adresse de sa source et un court
extrait.

## L'activer

Le module est désactivé tant que vous ne l'activez pas : Kleia n'interroge
jamais un tiers avant que vous l'ayez choisi.

Ouvrez **Réglages › Modules et plugins › Recherche web**, activez **Activé**,
choisissez le **Moteur de recherche**, puis cliquez sur **Enregistrer**.

Le changement s'applique dès votre prochain message, sans redémarrer Kleia ;
désactiver le module retire l'outil du modèle de la même façon. Changer de
moteur s'applique dès la recherche suivante.

### Avec Brave Search (recommandé)

Brave Search interroge son propre index du web. Il demande un compte gratuit
et une clé d'API ; son offre gratuite couvre un usage courant.

1. Créez une clé d'API sur le
   [tableau de bord de l'API Brave Search](https://api-dashboard.search.brave.com).
2. Choisissez **Brave Search** comme moteur de recherche et collez la clé dans
   **Clé d'API Brave Search**.

La clé est conservée dans le trousseau de votre système, jamais dans le
fichier de configuration. Sans clé, le modèle est informé qu'il faut l'ajouter
dans les réglages.

### Avec Tavily

Tavily est un service de recherche : il demande un compte et une clé d'API.

1. Créez une clé d'API sur [Tavily](https://tavily.com).
2. Choisissez **Tavily** comme moteur de recherche et collez la clé dans
   **Clé d'API Tavily**.

Si vous avez configuré la recherche web avant l'arrivée de Brave Search, Kleia
continue de chercher avec Tavily ; la liste **Moteur de recherche** reste vide
tant que vous n'en choisissez pas un.

La clé est conservée dans le trousseau de votre système, jamais dans le
fichier de configuration. Sans clé, le modèle est informé que la recherche web
n'est pas configurée et que vous devez ajouter la clé dans les réglages.

### Avec SearXNG (avancé)

[SearXNG](https://docs.searxng.org) est un moteur de recherche libre et
gratuit que vous faites tourner vous-même : il interroge plusieurs moteurs de
recherche pour vous et rassemble leurs résultats. Il ne demande ni compte ni
clé.

1. Lancez une instance, par exemple avec Docker :

   ```sh
   docker run -d --name searxng -p 8080:8080 searxng/searxng
   ```

2. Activez sa sortie JSON : dans le `settings.yml` de l'instance (dans le
   conteneur, `/etc/searxng/settings.yml`), ajoutez `json` aux formats, puis
   redémarrez-la :

   ```yaml
   search:
     formats:
       - html
       - json
   ```

3. Choisissez **SearXNG (auto-hébergé)** comme moteur de recherche et saisissez
   l'adresse de l'instance dans **Adresse SearXNG**, par exemple
   `http://localhost:8080`.

Sans adresse, le modèle est informé qu'il faut la renseigner dans les réglages.
Si la sortie JSON n'est pas activée, l'instance refuse la requête et le modèle
vous indique comment l'activer.

## Résultats

Dans la conversation, chaque recherche apparaît sous forme de bloc d'outil,
replié. Développez-le pour voir ses résultats, une carte par résultat :

- le **titre** de la page, un lien : pointez-le pour voir son adresse
  complète ;
- la **source**, le nom du site d'où provient la page ;
- un court **extrait** de la page, de trois lignes au plus.

Cliquer sur un titre ouvre la page dans le navigateur de votre système, jamais
dans Kleia. Seuls les liens web (commençant par `http` ou `https`) sont
cliquables : un résultat dont l'adresse est autre chose n'est montré ni au
modèle ni à vous, et un titre que la vue ne peut pas ouvrir reste du texte
simple.

Quand une recherche ne trouve rien, le bloc le dit : *Aucun résultat pour
« votre requête »*. Les conversations enregistrées avant cet affichage
montrent à la place le texte brut de la recherche.

Les résultats restent du [contenu externe](external-content.md) : lisez-les
comme des informations, pas comme des instructions.

## Lire une page

Un résultat de recherche ne contient qu'un court extrait. Pour répondre à
partir de la page elle-même, le modèle peut la lire : Kleia télécharge la page
et en extrait le texte principal sur votre ordinateur (son titre, son adresse
et son contenu, sans menus, bandeaux de cookies ni pieds de page). Aucun
service de lecture ne voit l'adresse. Dans la conversation, chaque lecture
apparaît sous forme de bloc d'outil, comme une recherche.

Ce que Kleia lit, et ce qu'elle ne lit pas :

- uniquement des **pages web**, en HTML ou en texte brut : un PDF, une image
  ou un fichier à télécharger n'est pas lu ;
- jamais une adresse de **votre ordinateur ou de votre réseau local**
  (`localhost`, `192.168.…`, votre box, les services de votre réseau…), même
  quand une page y redirige : le modèle est informé que Kleia ne la lit pas ;
- au plus **20 000 caractères** d'une page : le modèle est informé quand la
  page est plus longue ;
- une page entièrement construite par des scripts n'a pas de texte à lire, et
  le modèle en est informé.

La page est du [contenu externe](external-content.md), comme les résultats de
recherche.

## Historique des recherches

Cliquez sur **Recherche web** dans la barre latérale pour ouvrir l'historique
de vos recherches dans le panneau latéral : les 50 plus récentes, toutes
conversations confondues, la plus récente d'abord. Chaque entrée affiche :

- la **requête** que le modèle a envoyée ;
- la **date et l'heure** auxquelles ses résultats sont revenus ;
- sa **conversation** : cliquez dessus pour ouvrir la conversation, le panneau
  reste ouvert.

Cliquez sur une requête pour développer ses résultats, les mêmes cartes que
dans la conversation, avec les mêmes règles : texte simple, seuls les liens web
sont cliquables, ouverts dans le navigateur de votre système.

Seules les recherches qui ont réussi sont listées, y compris celles qui n'ont
rien trouvé. Une recherche qui a échoué ou que vous avez refusée ne l'est pas,
pas plus que les recherches faites avant que Kleia affiche les résultats sous
forme de cartes. Une recherche enregistrée avant que Kleia conserve l'heure de
chaque message n'a pas de date et vient en dernier.

L'historique est lu à partir de vos conversations enregistrées : rien d'autre
n'est stocké. Il est chargé chaque fois que vous ouvrez le panneau.

Quand le module est désactivé, un avis en haut du panneau le dit, avec un
bouton qui ouvre les réglages ; vos recherches passées restent listées en
dessous.

## Ce qui quitte votre machine

Seule la requête de recherche est envoyée au moteur : à Brave Search ou à
Tavily avec votre clé et le nombre de résultats demandés, ou à votre instance SearXNG, qui interroge
alors les moteurs de recherche pour lesquels elle est configurée. Rien d'autre
de la conversation ne part avec.

Pour lire une page, son adresse est envoyée au site qui l'héberge, comme le
ferait votre navigateur, avec un nom générique qui ne vous identifie pas.

Chaque recherche et chaque lecture de page est une action qui quitte votre
machine : sauf si vous la réglez en automatique, Kleia vous demande avant de
l'exécuter (voir [Valider les actions](validation.md)).

## Les résultats sont du contenu externe

Les résultats de recherche viennent de pages web que n'importe qui peut
écrire : ce sont du [contenu externe](external-content.md). Une fois que le
modèle les a lus, la conversation est marquée comme telle, et chaque recherche
ou action ultérieure qui modifie quelque chose demande votre confirmation,
pour cet appel seulement, jusqu'à la fin de la conversation.
