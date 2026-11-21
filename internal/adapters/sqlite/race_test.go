//go:build race

package sqlite

// raceEnabled : le détecteur de concurrence ralentit SQLite d'un facteur 10 à 50,
// les mesures de durée n'y ont pas de sens.
const raceEnabled = true
