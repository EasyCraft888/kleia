// Package command est le noyau de sécurité qui exécute les outils.
//
// Un module ou un plugin n'écrit que sa logique métier, sous la forme d'un
// Handler. Le cœur l'enveloppe dans une Command, aux champs non exportés,
// obtenue uniquement par Core.Wrap : toute exécution passe par
// Command.Execute, qui applique la politique de validation, l'Approver, le
// journal, le délai maximum et le marquage des résultats non fiables. Aucun
// chemin ne permet d'appeler le Handler sans elle.
package command
