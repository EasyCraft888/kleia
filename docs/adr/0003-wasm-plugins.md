# 0003 – WebAssembly comme format par défaut des plugins

- Statut : acceptée
- Date : 2026-11-21

## Contexte

Tout ce qui dépasse le cœur est un module ou un plugin. Les plugins sont
ajoutés par l'utilisateur, depuis un registre distant ou en local, et ont
accès à des données sensibles (emails, fichiers). Un manifeste déclare leurs
permissions ; encore faut-il qu'elles soient réellement appliquées, et pas
seulement affichées.

Go ne sait pas charger de code à chaud de façon fiable : le package `plugin`
est fragile (même version du compilateur et des dépendances) et ne fonctionne
pas sous Windows. Les binaires natifs en sous-processus fonctionnent partout,
mais ont accès à tout le système : les permissions du manifeste ne sont alors
qu'une déclaration.

## Décision

Les plugins backend sont par défaut des modules WebAssembly exécutés par
wazero, dans le processus de l'application :

- aucun accès aux fichiers ni au réseau par défaut ;
- seules les fonctions de l'hôte déclarées dans le manifeste et acceptées par
  l'utilisateur sont fournies au module ;
- chaque appel d'outil d'un plugin, et chaque appel de module par un plugin,
  passe par une `Command` du cœur (voir 0005) ;
- limites de mémoire et de temps par plugin ;
- un seul fichier `.wasm` pour tous les systèmes et architectures.

Deux exceptions, signalées explicitement à l'utilisateur :

- **plugins privilégiés** : binaires natifs en sous-processus pour les besoins
  système (ex. Docker), avec revue renforcée et un binaire par système ;
- **serveurs MCP distants** : invérifiables, toujours traités comme à effet de
  bord et à sortie non fiable.

## Conséquences

- Les capacités du manifeste deviennent une garantie technique : un plugin en
  lecture seule ne reçoit que des fonctions de l'hôte en lecture seule.
- wazero est écrit en Go pur : aucune dépendance native, compilation croisée
  préservée.
- Distribution simplifiée : une archive unique par version de plugin.
- Contrepartie : langages limités à ceux qui compilent bien en Wasm (Go,
  Rust…) ; TypeScript passera par un interpréteur (QuickJS) après la V0.
- Coût de performance de l'interprétation ou de la compilation Wasm,
  négligeable face à la latence des modèles.
- Le SDK Go (`pkg/sdk`) doit masquer la plomberie des fonctions de l'hôte.
