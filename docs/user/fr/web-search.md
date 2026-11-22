# Recherche web

Avec le module Recherche web, Kleia peut chercher sur le web pendant qu'elle
travaille pour vous. Le modèle envoie une requête au fournisseur de recherche,
[Tavily](https://tavily.com), et reçoit en retour une liste numérotée de
résultats, chacun avec son titre, l'adresse de sa source et un court extrait.

## L'activer

Le module est désactivé tant que vous ne l'activez pas : Kleia n'interroge
jamais un tiers avant que vous l'ayez choisi.

1. Créez une clé d'API sur [Tavily](https://tavily.com).
2. Ouvrez **Réglages › Modules et plugins › Recherche web**.
3. Activez **Activé**, collez la clé dans **Clé d'API**, puis cliquez sur
   **Enregistrer**.

La clé est conservée dans le trousseau de votre système, jamais dans le
fichier de configuration. Le changement s'applique dès votre prochain message,
sans redémarrer Kleia ; désactiver le module retire l'outil du modèle de la
même façon.

Sans clé, le modèle est informé que la recherche web n'est pas configurée et
que vous devez ajouter la clé dans les réglages.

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

Seules la requête de recherche et le nombre de résultats demandés sont envoyés
à Tavily, avec votre clé. Rien d'autre de la conversation ne part avec.

Chaque recherche est une action qui quitte votre machine : sauf si vous la
réglez en automatique, Kleia vous demande avant de l'exécuter (voir
[Valider les actions](validation.md)).

## Les résultats sont du contenu externe

Les résultats de recherche viennent de pages web que n'importe qui peut
écrire : ce sont du [contenu externe](external-content.md). Une fois que le
modèle les a lus, la conversation est marquée comme telle, et chaque recherche
ou action ultérieure qui modifie quelque chose demande votre confirmation,
pour cet appel seulement, jusqu'à la fin de la conversation.
