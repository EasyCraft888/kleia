# Sous-agents

Pour une tâche large, comme comparer plusieurs notes ou chercher dans
quelques sources, l'assistante peut confier une partie du travail à un
**sous-agent**. Un sous-agent est un assistant qui travaille sur cette seule
tâche, puis rend sa réponse à l'assistante. Votre conversation garde la
réponse, pas chacune des étapes qui y ont mené.

## Comment se passe une délégation

L'assistante choisit le nom du sous-agent (par exemple `research`), rédige sa
tâche et lui donne certains de ses propres outils, par exemple seulement la
lecture des notes. Elle peut aussi choisir un autre de vos modèles ; sinon le
sous-agent utilise le modèle de la conversation.

- Le sous-agent part de la tâche seule. Il ne voit pas la conversation.
- Il ne peut utiliser que les outils qu'on lui a donnés, et ne vous pose
  jamais de questions.
- Il ne peut pas confier de travail à un autre sous-agent.
- Sa réponse revient à l'assistante, qui poursuit.

Une conversation sur un modèle local ne délègue qu'à des modèles locaux : ce
qui reste sur votre machine n'en sort pas par un sous-agent.

## Vos règles s'appliquent toujours

Un sous-agent n'a aucun droit propre. Chacune de ses actions suit vos niveaux
de validation, comme celles de l'assistante (voir [Validation](validation.md)).
Quand l'une de ses actions vous est demandée, la fenêtre le nomme dans la
chaîne d'appel : « Assistant › sous-agent « research » › notes.create ». Si
vous refusez, le sous-agent en est informé et poursuit sans.

La délégation elle-même (`core.delegate`) s'exécute automatiquement par
défaut. Vous pouvez la régler sur « À confirmer » ou « Interdit » comme tout
autre outil.

## Limites

- Arrêter votre demande arrête aussi le sous-agent.
- Un sous-agent fait au plus 10 appels au modèle. Il s'arrête alors, et
  l'assistante apprend qu'il n'a pas terminé.
- Une délégation peut durer jusqu'à 10 minutes, y compris le temps que vous
  mettez à répondre à ses validations.
- Un sous-agent a son propre brouillon, vide au départ. Il est supprimé
  quand le sous-agent termine ou s'arrête, et le brouillon de la conversation
  reste tel quel.

## Coûts

Chaque appel au modèle d'un sous-agent compte sur votre conversation, sur le
modèle du sous-agent, même s'il ne termine pas. Vous le voyez dans la ligne
de consommation sous la réponse, le total de la conversation, l'écran des
coûts et le budget mensuel (voir [Interface](interface.md#couts)). Un budget
atteint envoie son alerte ; il n'arrête pas le sous-agent.

## Contenu externe

Un sous-agent d'une conversation contenant du contenu externe démarre avec
les mêmes restrictions. Quand un sous-agent lit du contenu externe (une page
web, un email), sa réponse compte comme du contenu externe et la
conversation est traitée comme telle (voir
[Contenu externe](external-content.md)). C'est vrai même pour une source
que vous avez épargnée dans **Réglages › Contamination** : Kleia ne peut pas
savoir de quelle source vient la réponse du sous-agent.
