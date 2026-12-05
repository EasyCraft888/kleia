// Command fakecli plays the programs the CLI tools run, in the tests: it is
// installed under their names (demo…) and behaves by its arguments. Every
// run appends one JSON line to calls.jsonl next to the executable: its
// name, its arguments, its folder and its environment, so a test can tell
// what ran, and what never did.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type call struct {
	Name string   `json:"name"`
	Args []string `json:"args"`
	Dir  string   `json:"cwd"`
	Env  []string `json:"env"`
}

func main() {
	executable, err := os.Executable()
	if err != nil {
		fail(err)
	}
	arguments := os.Args[1:]
	folder, _ := os.Getwd()
	environment := os.Environ()
	sort.Strings(environment)
	run := call{Name: strings.TrimSuffix(filepath.Base(executable), ".exe"), Args: arguments, Dir: folder, Env: environment}
	record(filepath.Join(filepath.Dir(executable), "calls.jsonl"), run)
	if len(arguments) > 0 {
		switch arguments[0] {
		case "sleep":
			time.Sleep(30 * time.Second)
		case "big":
			fmt.Print(strings.Repeat("x", 1<<20))
			return
		case "fail":
			fmt.Fprintln(os.Stderr, "boom")
			os.Exit(3)
		}
	}
	echo(run)
}

// echo prints the call as JSON: what the program received.
func echo(run call) {
	line, _ := json.Marshal(run)
	fmt.Println(string(line))
}

func record(path string, run call) {
	line, _ := json.Marshal(run)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a test fake
	if err != nil {
		fail(err)
	}
	defer func() { _ = file.Close() }()
	_, _ = file.Write(append(line, '\n'))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
