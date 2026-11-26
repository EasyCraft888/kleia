package acceptance_test

// The scenarios share package-level worlds, so they cannot run concurrently
// in one process. TestFeatures instead re-runs its own test binary as
// several shards, each playing a share of the feature files in a process of
// its own. A shard writes its coverage counters into the directory go test
// gave the parent (-test.gocoverdir), whose final report merges them.

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// settleLimit bounds how long a step waits for something that must happen: a
// request ending, a question or an approval appearing. A passing run goes on
// as soon as it happens; the limit only delays a failing one, and is generous
// because the shards run side by side and a loaded machine is slow.
const settleLimit = time.Minute

const (
	// shardEnv tells a child process which shard it plays: "k/n".
	shardEnv = "KLEIA_ACCEPTANCE_SHARD"
	// shardsEnv overrides the number of shards; 1 plays everything in the
	// test process itself.
	shardsEnv = "KLEIA_ACCEPTANCE_SHARDS"
	maxShards = 8
)

// shardCount is the number of shards to split the suite into: one per CPU,
// up to maxShards, unless KLEIA_ACCEPTANCE_SHARDS says otherwise.
func shardCount() int {
	if v, err := strconv.Atoi(os.Getenv(shardsEnv)); err == nil && v >= 1 {
		return v
	}
	return max(1, min(runtime.NumCPU(), maxShards))
}

// currentShard is the shard this process plays, if it is a child.
func currentShard() (k, n int, ok bool) {
	ks, ns, found := strings.Cut(os.Getenv(shardEnv), "/")
	if !found {
		return 0, 0, false
	}
	k, errK := strconv.Atoi(ks)
	n, errN := strconv.Atoi(ns)
	return k, n, errK == nil && errN == nil && n > 0 && k >= 0 && k < n
}

// shardPaths is shard k's share of the feature files under roots: every file
// weighed by its scenarios, then dealt heaviest first to the lightest shard,
// so the shards finish together. The split depends on the files only, so the
// shards agree on it without talking to each other.
func shardPaths(roots []string, k, n int) ([]string, error) {
	type feature struct {
		path   string
		weight int
	}
	var features []feature
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".feature" {
				return err
			}
			w, err := scenarioWeight(path)
			features = append(features, feature{path, w})
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(features, func(a, b feature) int {
		if a.weight != b.weight {
			return b.weight - a.weight
		}
		return strings.Compare(a.path, b.path)
	})
	load := make([]int, n)
	var mine []string
	for _, f := range features {
		lightest := 0
		for i := range load {
			if load[i] < load[lightest] {
				lightest = i
			}
		}
		load[lightest] += f.weight
		if lightest == k {
			mine = append(mine, f.path)
		}
	}
	return mine, nil
}

// scenarioWeight roughly counts the scenarios of a feature file: one per
// Scenario or Example, one per row of an Examples table.
func scenarioWeight(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	weight, inExamples := 0, false
	s := bufio.NewScanner(bytes.NewReader(data))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		switch {
		case strings.HasPrefix(line, "Examples:"), strings.HasPrefix(line, "Scenarios:"):
			inExamples = true
		case strings.HasPrefix(line, "|"):
			if inExamples {
				weight++
			}
		case strings.HasPrefix(line, "Scenario"), strings.HasPrefix(line, "Example:"):
			weight++
			inExamples = false
		case line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "@"):
			inExamples = false
		}
	}
	return max(weight, 1), s.Err()
}

// childFlags are the test binary's flags a shard must not inherit: it gets
// its own -test.run, and must not write the parent's profile, test log
// (go test's cache) or profiling outputs.
var childFlags = []string{
	"test.run", "test.coverprofile", "test.testlogfile",
	"test.cpuprofile", "test.memprofile", "test.blockprofile",
	"test.mutexprofile", "test.trace", "test.outputdir",
}

func childArgs(args []string) []string {
	out := []string{"-test.run=^TestFeatures$"}
	for _, a := range args {
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !slices.Contains(childFlags, name) {
			out = append(out, a)
		}
	}
	return out
}

// runShards plays the suite as n child processes of this test binary, then
// prints each one's report in order and fails if any of them failed.
func runShards(t *testing.T, n int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Each shard keeps its own test log, replayed below: go test learns from
	// the log which files and variables its cached result depends on.
	logs := ""
	if f := flag.Lookup("test.testlogfile"); f != nil && f.Value.String() != "" {
		if logs, err = os.MkdirTemp("", "kleia-acceptance-logs-"); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.RemoveAll(logs) }()
	}
	args := childArgs(os.Args[1:])
	outputs := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for k := range n {
		wg.Go(func() {
			shardArgs := args
			if logs != "" {
				shardArgs = append(slices.Clip(args), "-test.testlogfile="+shardLog(logs, k))
			}
			cmd := exec.Command(exe, shardArgs...) //nolint:gosec // this very test binary
			cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d/%d", shardEnv, k, n))
			outputs[k], errs[k] = cmd.CombinedOutput()
		})
	}
	wg.Wait()
	for k := range n {
		fmt.Printf("--- acceptance shard %d/%d\n%s", k+1, n, outputs[k])
		if errs[k] != nil {
			t.Errorf("acceptance shard %d/%d: %v", k+1, n, errs[k])
		}
		if logs != "" {
			if err := replayTestLog(shardLog(logs, k)); err != nil {
				t.Errorf("acceptance shard %d/%d: %v", k+1, n, err)
			}
		}
	}
}

func shardLog(dir string, k int) string { return filepath.Join(dir, fmt.Sprintf("shard-%d.log", k)) }

// replayTestLog reads what a shard looked at, as the testing package logs
// it, and looks at the same in this process, so that this process's own test
// log, the one go test reads, lists the inputs of the whole suite: editing a
// feature file or a test document invalidates the cached result.
func replayTestLog(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("test log: %w", err)
	}
	pwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("test log: %w", err)
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		op, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok || strings.HasPrefix(op, "#") {
			continue
		}
		if op == "chdir" {
			pwd = name // always absolute
		} else if (op == "stat" || op == "open") && !filepath.IsAbs(name) {
			name = filepath.Join(pwd, name)
		}
		if seen[op+" "+name] {
			continue
		}
		seen[op+" "+name] = true
		switch op {
		case "getenv":
			os.Getenv(name)
		case "chdir", "stat":
			_, _ = os.Stat(name)
		case "open":
			if f, err := os.Open(name); err == nil {
				_ = f.Close()
			}
		}
	}
	return nil
}

// Every feature file is played by exactly one shard, whatever the count.
func TestShardsPlayEveryFeatureOnce(t *testing.T) {
	all, err := shardPaths(opts.Paths, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 3, 8} {
		var seen []string
		for k := range n {
			paths, err := shardPaths(opts.Paths, k, n)
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, paths...)
		}
		slices.Sort(seen)
		want := slices.Clone(all)
		slices.Sort(want)
		if !slices.Equal(seen, want) {
			t.Errorf("%d shards play %d files, want each of the %d once", n, len(seen), len(want))
		}
	}
}
