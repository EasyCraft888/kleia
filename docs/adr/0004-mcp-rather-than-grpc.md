# 0004 – MCP plutôt que gRPC pour le protocole des plugins

- Statut : acceptée
- Date : 2026-11-21

## Contexte

Un plugin expose des outils (nom, description, schéma JSON des arguments) que
le cœur présente au modèle, et peut appeler en retour les outils des modules
de l'hôte (`files.read`, `email.send`…). Il faut un protocole entre l'hôte et
le plugin, qu'il s'agisse d'un module Wasm, d'un binaire privilégié en
sous-processus ou d'un serveur distant.

Options étudiées :

- **gRPC avec hashicorp/go-plugin** : éprouvé, typé, performant. Mais il
  suppose un sous-processus et un port local, des fichiers protobuf à
  maintenir, et il n'ouvre sur aucun écosystème d'outils existants.
- **MCP (Model Context Protocol)** : conçu précisément pour exposer des outils
  à des modèles, avec découverte (poignée de main, liste des outils), schémas
  JSON, et un fonctionnement bidirectionnel. Large écosystème de serveurs
  existants.

## Décision

Les plugins exposent leurs outils selon le protocole MCP :

- plugins Wasm : MCP transporté par les fonctions de l'hôte ;
- plugins privilégiés : MCP sur stdio ;
- serveurs distants : MCP par l'adaptateur `internal/adapters/mcpclient`.

Les plugins appellent les modules par un serveur MCP de l'hôte, sur un canal
dédié protégé par un jeton. Le typage côté auteur est apporté par les clients
générés du SDK (`pkg/sdk`, `tools/codegen`) à partir des schémas des outils.

## Conséquences

- Compatibilité avec tout l'écosystème MCP : un serveur MCP existant devient un
  plugin sans adaptation.
- Plugins écrits dans n'importe quel langage disposant d'une implémentation
  MCP.
- Aucun port réseau ouvert pour les plugins locaux.
- La forme des outils (schéma JSON) est la même pour le modèle, pour les
  modules et pour les plugins.
- Les performances supérieures de gRPC sont sans effet face à la latence des
  modèles.
- Contrepartie : pas de typage fort sur le fil ; il faut valider les arguments
  contre le schéma à chaque appel (fait par la `Command`, voir 0005) et suivre
  les évolutions de la spécification MCP.
