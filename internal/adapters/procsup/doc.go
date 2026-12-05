// Package procsup supervises the child processes Kleia runs (ffmpeg, the
// local transcriber) so that none outlives Kleia.
//
// On Unix a child runs under a supervisor: Kleia's own executable started in
// supervisor mode (RunSupervisorIfAsked, called first thing in main), which
// kills the child as soon as Kleia is gone. On Windows the child is put in a
// job object that the system kills with Kleia.
//
// Attach follows, on macOS, every process the child forks, even one that
// leaves its group and session, so that releasing it kills them all: no
// process outlives its call (ADR 0053).
package procsup
