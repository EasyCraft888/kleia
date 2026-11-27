package wasmhost_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/ports"
)

// The runtime is compiled once for the package, as cmd/assistant does: the
// tests run on the real embedded CPython-WASI (task python:runtime).
var (
	pythonOnce sync.Once
	pythonRT   *wasmhost.Python
	pythonErr  error
)

func python(t *testing.T) *wasmhost.Python {
	t.Helper()
	pythonOnce.Do(func() { pythonRT, pythonErr = wasmhost.NewPython() })
	if pythonErr != nil {
		t.Fatalf("NewPython: %v", pythonErr)
	}
	return pythonRT
}

func runPython(t *testing.T, script string) ports.PythonResult {
	t.Helper()
	res, err := python(t).Run(context.Background(), ports.PythonRun{Script: script, Scratch: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return res
}

// hostFile is a file of this computer, outside every mount.
func hostFile(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(path, []byte("the launch codes"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(path)
}

func TestPythonRunsAScript(t *testing.T) {
	res := runPython(t, "import statistics\nprint(statistics.mean([1, 2, 3]))")
	if res.ExitCode != 0 || string(res.Stdout) != "2\n" || len(res.Stderr) != 0 {
		t.Fatalf("result = %d %q %q, want 0 \"2\\n\"", res.ExitCode, res.Stdout, res.Stderr)
	}
	if res.Truncated || res.ScratchWritten {
		t.Fatalf("truncated %v, scratch written %v; want neither", res.Truncated, res.ScratchWritten)
	}
}

func TestPythonExitStatusIsAResult(t *testing.T) {
	res := runPython(t, "import sys\nsys.stderr.write('bad\\n')\nsys.exit(3)")
	if res.ExitCode != 3 || string(res.Stderr) != "bad\n" {
		t.Fatalf("result = %d %q, want 3 \"bad\\n\"", res.ExitCode, res.Stderr)
	}
}

func TestPythonClocksAndRandomAreReal(t *testing.T) {
	res := runPython(t, "import os, time\nprint(int(time.time()))\nprint(os.urandom(16).hex())\nprint(os.urandom(16).hex())")
	lines := strings.Fields(string(res.Stdout))
	if len(lines) != 3 {
		t.Fatalf("output %q", res.Stdout)
	}
	if got, err := strconv.ParseInt(lines[0], 10, 64); err != nil || got < time.Now().Unix()-60 || got > time.Now().Unix()+60 {
		t.Fatalf("time.time() = %s, want the real time", lines[0])
	}
	if lines[1] == lines[2] || lines[1] == strings.Repeat("0", 32) {
		t.Fatalf("os.urandom gave %s then %s, want random bytes", lines[1], lines[2])
	}
}

func TestPythonPathOpenOutsideTheMountsFails(t *testing.T) {
	secret := hostFile(t)
	for name, open := range map[string]string{
		"absolute":   `f = open("` + secret + `")`,
		"relative":   `os.chdir("/tmp"); f = open("../" * 64 + "` + strings.TrimPrefix(secret, "/") + `")`,
		"stdlib dot": `f = open("/usr/local/lib/../../../` + strings.TrimPrefix(secret, "/") + `")`,
	} {
		t.Run(name, func(t *testing.T) {
			res := runPython(t, "import os\ntry:\n    "+open+"\n    print('read:', f.read())\nexcept OSError as e:\n    print('refused:', type(e).__name__)")
			if !strings.HasPrefix(string(res.Stdout), "refused:") || strings.Contains(string(res.Stdout), "launch codes") {
				t.Fatalf("output %q %q, want refused", res.Stdout, res.Stderr)
			}
		})
	}
}

// wazero refuses an absolute target itself; a relative one climbing out
// of /tmp would be created on the host and followed there: the scratch
// refuses every link.
func TestPythonPathSymlinkEscapeFails(t *testing.T) {
	secret := hostFile(t)
	relative := strings.Repeat("../", 64) + strings.TrimPrefix(secret, "/")
	for name, link := range map[string]string{
		"absolute target": `os.symlink("` + secret + `", "/tmp/link")`,
		"relative target": `os.symlink("` + relative + `", "/tmp/link")`,
		"hard link":       `os.link("/tmp/` + relative + `", "/tmp/link")`,
	} {
		t.Run(name, func(t *testing.T) {
			res := runPython(t, "import os\ntry:\n    "+link+"\n    print('linked')\nexcept OSError as e:\n    print('refused:', type(e).__name__)\n"+
				"try:\n    print('read:', open('/tmp/link').read())\nexcept OSError as e:\n    print('refused:', type(e).__name__)")
			out := string(res.Stdout)
			if strings.Count(out, "refused:") != 2 || strings.Contains(out, "launch codes") {
				t.Fatalf("output %q %q, want the link and the read refused", out, res.Stderr)
			}
		})
	}
}

func TestPythonStdlibIsReadOnly(t *testing.T) {
	res := runPython(t, `try:
    open("/usr/local/lib/python3.15/os.py", "a").write("x")
    print("written")
except OSError as e:
    print("refused:", type(e).__name__)`)
	if !strings.HasPrefix(string(res.Stdout), "refused:") {
		t.Fatalf("output %q %q, want refused", res.Stdout, res.Stderr)
	}
}

func TestPythonEachRunIsFresh(t *testing.T) {
	first := runPython(t, "open('/tmp/left.txt', 'w').write('x')\nimport builtins\nbuiltins.kept = 1\nprint('written')")
	if !first.ScratchWritten {
		t.Fatal("the first run wrote /tmp/left.txt, ScratchWritten is false")
	}
	second := runPython(t, "import os, builtins\nprint(os.listdir('/tmp'), hasattr(builtins, 'kept'))")
	if string(second.Stdout) != "[] False\n" || second.ScratchWritten {
		t.Fatalf("the second run saw %q (scratch written %v), want a fresh /tmp and interpreter", second.Stdout, second.ScratchWritten)
	}
}

func TestPythonWithoutScratchHasNoTmp(t *testing.T) {
	res, err := python(t).Run(context.Background(), ports.PythonRun{Script: "import os\nprint(os.path.exists('/tmp'))"})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "False\n" {
		t.Fatalf("output %q %q, want no /tmp", res.Stdout, res.Stderr)
	}
}

func TestPythonRefusesAFolder(t *testing.T) {
	_, err := python(t).Run(context.Background(), ports.PythonRun{Script: "print(1)", Folder: t.TempDir()})
	if err == nil {
		t.Fatal("a run naming a folder ran")
	}
}

func TestPythonCapsTheOutput(t *testing.T) {
	res, err := python(t).Run(context.Background(), ports.PythonRun{Script: "print('x' * 100)", MaxOutput: 10})
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "xxxxxxxxxx" || !res.Truncated {
		t.Fatalf("output %q truncated %v, want 10 bytes, cut", res.Stdout, res.Truncated)
	}
}

func TestPythonMemoryLimit(t *testing.T) {
	_, err := python(t).Run(context.Background(), ports.PythonRun{Script: "data = bytearray(300 * 1024 * 1024)\nprint('allocated')"})
	if !errors.Is(err, ports.ErrPythonMemoryLimit) {
		t.Fatalf("err = %v, want ErrPythonMemoryLimit", err)
	}
}

func TestPythonMemoryErrorCaughtIsAResult(t *testing.T) {
	res := runPython(t, "try:\n    data = bytearray(300 * 1024 * 1024)\nexcept MemoryError:\n    print('too big')")
	if res.ExitCode != 0 || string(res.Stdout) != "too big\n" {
		t.Fatalf("result = %d %q %q, want 0 \"too big\\n\"", res.ExitCode, res.Stdout, res.Stderr)
	}
}

func TestPythonStopsWhenTheContextEnds(t *testing.T) {
	p := python(t)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := p.Run(ctx, ports.PythonRun{Script: "while True:\n    pass"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the script stopped after %v", took)
	}
}

// The scratch is a working folder: the usual file calls of a script work
// in it.
func TestPythonScratchWorks(t *testing.T) {
	res := runPython(t, `import os, shutil, tempfile
os.makedirs("/tmp/a/b")
with open("/tmp/a/b/f.txt", "w") as f:
    f.write("one\n")
with open("/tmp/a/b/f.txt", "a") as f:
    f.write("two\n")
with open("/tmp/a/b/f.txt", "r+") as f:
    f.seek(0, 2)
    f.write("three\n")
os.rename("/tmp/a/b/f.txt", "/tmp/a/g.txt")
os.utime("/tmp/a/g.txt", (1, 2))
with tempfile.NamedTemporaryFile(dir="/tmp", delete=False) as t:
    t.write(b"x")
print(open("/tmp/a/g.txt").read().split(), os.stat("/tmp/a/g.txt").st_mtime, sorted(os.listdir("/tmp/a")))
print(sorted(e.name for e in os.scandir("/tmp")) == sorted(["a", os.path.basename(t.name)]))
shutil.rmtree("/tmp/a")
os.remove(t.name)
print(os.listdir("/tmp"))`)
	want := "['one', 'two', 'three'] 2.0 ['b', 'g.txt']\nTrue\n[]\n"
	if res.ExitCode != 0 || string(res.Stdout) != want {
		t.Fatalf("result = %d %q %q, want %q", res.ExitCode, res.Stdout, res.Stderr, want)
	}
}

// Windows reads `\` as a separator and `C:` as a volume: the scratch
// refuses both, so that a name cannot climb out of /tmp on the host.
func TestPythonScratchRefusesWindowsPaths(t *testing.T) {
	for name, path := range map[string]string{
		"backslashes": `/tmp/..\\..\\..\\..\\..\\..\\..\\escaped`,
		"drive":       `/tmp/C:\\escaped`,
	} {
		t.Run(name, func(t *testing.T) {
			res := runPython(t, "import os\nfor call in (lambda: open('"+path+"', 'w'), lambda: os.mkdir('"+path+"'), "+
				"lambda: os.rename('/tmp/a', '"+path+"'), lambda: os.remove('"+path+"')):\n"+
				"    try:\n        call()\n        print('done')\n    except OSError as e:\n        print('refused')\nopen('/tmp/a', 'w')\n"+
				"try:\n    os.rename('/tmp/a', '"+path+"')\n    print('done')\nexcept OSError:\n    print('refused')")
			if got := string(res.Stdout); got != strings.Repeat("refused\n", 5) {
				t.Fatalf("output %q %q, want every call refused", got, res.Stderr)
			}
		})
	}
}

func TestPythonRunsTwoScriptsAtOnce(t *testing.T) {
	p := python(t)
	var wg sync.WaitGroup
	results := make([]ports.PythonResult, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			results[i], errs[i] = p.Run(context.Background(), ports.PythonRun{Script: "print(" + strconv.Itoa(i) + ")", Scratch: true})
		})
	}
	wg.Wait()
	for i := range 2 {
		if errs[i] != nil || string(results[i].Stdout) != strconv.Itoa(i)+"\n" {
			t.Fatalf("run %d = %q %v", i, results[i].Stdout, errs[i])
		}
	}
}

// Past two scripts running, a third waits for one of them to end.
func TestPythonCapsTheScriptsRunningAtOnce(t *testing.T) {
	p := python(t)
	busy, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { _, _ = p.Run(busy, ports.PythonRun{Script: "while True:\n    pass"}) })
	}
	defer wg.Wait()
	defer stop()
	time.Sleep(200 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := p.Run(ctx, ports.PythonRun{Script: "print(1)"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a third script ran beside two: err = %v", err)
	}
	stop()
	wg.Wait()
	if res, err := p.Run(context.Background(), ports.PythonRun{Script: "print(1)"}); err != nil || string(res.Stdout) != "1\n" {
		t.Fatalf("after the two ended: %q %v", res.Stdout, err)
	}
}
