// Package registry agrège les outils des modules et des plugins actifs.
//
// Il n'accepte que des *command.Command construites par le cœur : un outil ne
// s'exécute qu'à travers sa Command. Les noms sont uniques, et les outils
// interdits par l'utilisateur n'apparaissent jamais dans la liste envoyée au
// modèle.
package registry
