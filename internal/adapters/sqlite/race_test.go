//go:build race

package sqlite

// raceEnabled: the race detector slows SQLite down by a factor of 10 to 50,
// so duration measurements are meaningless there.
const raceEnabled = true
