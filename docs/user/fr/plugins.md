# Installer un plugin

Kleia installe un plugin à partir d'un zip que vous avez déjà.

1. Ouvrez les Réglages, puis Plugins, et choisissez le zip.
2. Kleia liste les outils du plugin et les outils de module qu'il veut
   appeler. Un outil est nommé `local.` suivi de l'identifiant du plugin et du
   nom de l'outil (`local.weather.forecast`). Un plugin qui dépend d'autres
   plugins les liste aussi, avec les versions qu'il lui faut, et les outils de
   ces plugins qu'il peut appeler.
3. Acceptez ou annulez. Annuler n'installe rien et laisse en place une version
   déjà installée.
4. Une mise à jour ne redemande votre accord que si le plugin veut une
   nouvelle capacité, un nouvel outil de module ou une nouvelle dépendance, ou
   partage un nouvel outil avec d'autres plugins. Refuser conserve la version
   installée.
5. Un nouvel outil de plugin reste « à confirmer » tant que vous ne le
   changez pas dans Permissions. Installer un plugin n'écrit aucune règle de
   permission.

Un plugin non signé est marqué local, non vérifié. Un plugin signé par un
auteur que vous n'avez pas accepté est marqué auteur inconnu. Un auteur de
confiance n'a pas de badge.

## Plugins qui dépendent d'autres plugins

Un plugin peut dépendre d'autres plugins et appeler certains de leurs outils.
Installez d'abord les plugins dont il dépend : l'installation est refusée, en
nommant le plugin en cause, quand

- un plugin dont il dépend n'est pas installé ;
- la version installée n'est pas une de celles qu'il accepte (il demande
  `^1.0.0` et `2.1.0` est installée) ;
- les plugins finiraient par dépendre d'eux-mêmes en boucle.

Un plugin n'appelle que les outils que les plugins dont il dépend choisissent
de partager. Un outil partagé peut être réservé aux plugins : l'assistant ne
le voit alors jamais. Chacun de ces appels passe par Permissions comme les
autres : un outil « à confirmer » vous demande toujours, et la fenêtre
d'approbation montre quel plugin a demandé.

Kleia lance le plugin que vous venez d'installer. Tant qu'il ne lance pas tous
les plugins installés à l'ouverture, un plugin dont la dépendance ne tourne
pas reçoit une erreur des outils de cette dépendance.

## Pour les auteurs de plugins

`plugin.yaml` déclare les plugins dont il dépend, et les outils qu'il partage :

```yaml
capabilities: [modules]
dependencies:
  - id: contacts
    version: "^1.0.0"   # 1.2.3 (cette version), ~1.2.3 (1.2.x) ou ^1.2.3 (1.x)
exports:
  lookup: plugins       # les autres plugins seulement
  share: both           # les autres plugins et l'assistant
```

La `version` d'un plugin s'écrit `MAJEURE.MINEURE.CORRECTIF` (`1.4.0`). Un
plugin qui a des dépendances a besoin de la capacité `modules`. Un outil
absent de `exports` est réservé à l'assistant. Un export doit nommer un outil
que le plugin liste, sinon l'installation est refusée.
