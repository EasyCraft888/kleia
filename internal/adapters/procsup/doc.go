// Package procsup supervises the child processes Kleia runs (llama-server,
// the allowlisted command-line programs) so that none outlives Kleia.
//
// On Unix a child runs under a supervisor: Kleia's own executable started in
// supervisor mode (RunSupervisorIfAsked, called first thing in main), which
// kills the child as soon as Kleia is gone. On Windows the child is put in a
// job object that the system kills with Kleia.
package procsup
