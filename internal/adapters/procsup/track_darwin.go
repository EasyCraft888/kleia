//go:build darwin

package procsup

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// macOS has neither a pid namespace nor a subreaper, and its kqueue no
// longer follows forks (NOTE_TRACK): a process that leaves the group
// (setsid, setpgid) escapes a group kill. So the tree of the call is
// followed: kqueue reports every fork of a known process, and a scan then
// adds every process whose parent is known. The parent is told by its
// unique id, which macOS never reuses and keeps when an orphan is adopted
// by launchd: an orphan is still found once its parent is gone.
const (
	// procInfoCallPidInfo and procPidUniqueIdentifierInfo are the call and
	// the flavor of proc_info that give a process's unique id and its
	// parent's (xnu bsd/sys/proc_info_private.h).
	procInfoCallPidInfo         = 2
	procPidUniqueIdentifierInfo = 17
	// zombieState is the p_stat of a zombie: it can neither fork nor be
	// identified.
	zombieState = 5
	// backstop is the longest wait between two scans: kqueue may miss a
	// fork made before the parent was watched.
	backstop = 100 * time.Millisecond
	// maxRounds bounds the stop-then-scan rounds of the end of a call.
	maxRounds = 64
	// wakeIdent is the user event that wakes the follower up to stop it.
	wakeIdent = 1
)

// uniqueIdentifierInfo is struct proc_uniqidentifierinfo.
type uniqueIdentifierInfo struct {
	executableUUID          [16]byte
	uniqueID                uint64
	parentUniqueID          uint64
	idVersion               int32
	originalParentIDVersion int32
	reserved                [2]uint64
}

// identity is what tells a process apart from the one a reused pid names.
type identity struct {
	unique, parent uint64
}

// identify returns the unique ids of a live process and of its parent.
func identify(pid int) (identity, bool) {
	var info uniqueIdentifierInfo
	size := unsafe.Sizeof(info)
	// x/sys has no wrapper for libproc's proc_pidinfo and Kleia builds this
	// package without cgo: the call goes through libSystem's syscall(2).
	copied, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, procInfoCallPidInfo, uintptr(pid), procPidUniqueIdentifierInfo, 0, //nolint:staticcheck // see above
		uintptr(unsafe.Pointer(&info)), size) //nolint:gosec // proc_info fills the struct it is given, as libproc's proc_pidinfo does
	if errno != 0 || copied != size || info.uniqueID == 0 {
		return identity{}, false
	}
	return identity{unique: info.uniqueID, parent: info.parentUniqueID}, true
}

// tree is the processes of one call.
type tree struct {
	root    int
	start   unix.Timeval
	queue   int
	members map[uint64]int // unique id → pid, the dead included
	// stopping asks the follower to stop; stopped is closed once it has.
	stopping atomic.Bool
	stopped  chan struct{}
}

// track follows every process the command starts until release, which
// stops them all, then kills them.
func track(command *exec.Cmd) (func(), error) {
	queue, err := unix.Kqueue()
	if err != nil {
		return nil, fmt.Errorf("procsup: kqueue: %w", err)
	}
	wake := unix.Kevent_t{Ident: wakeIdent, Filter: unix.EVFILT_USER, Flags: unix.EV_ADD | unix.EV_CLEAR}
	if _, err := unix.Kevent(queue, []unix.Kevent_t{wake}, nil, nil); err != nil {
		_ = unix.Close(queue)
		return nil, fmt.Errorf("procsup: kqueue: %w", err)
	}
	tree := &tree{root: command.Process.Pid, queue: queue, members: map[uint64]int{}, stopped: make(chan struct{})}
	// The command is not waited for yet: even exited, its pid is its own.
	if info, err := unix.SysctlKinfoProc("kern.proc.pid", tree.root); err == nil {
		tree.start = info.Proc.P_starttime
	}
	if root, ok := identify(tree.root); ok {
		tree.members[root.unique] = tree.root
		tree.watch(tree.root)
	}
	tree.scan()
	go tree.follow()
	var once sync.Once
	return func() { once.Do(tree.end) }, nil
}

// watch asks kqueue for the forks of a process. A process already gone is
// not an error: the scans find what it left.
func (tree *tree) watch(pid int) {
	event := unix.Kevent_t{
		Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_CLEAR, //nolint:gosec // a pid is positive
		Fflags: unix.NOTE_FORK | unix.NOTE_EXIT,
	}
	_, _ = unix.Kevent(tree.queue, []unix.Kevent_t{event}, nil, nil)
}

// follow scans on every fork reported, and at least every backstop, until
// end asks it to stop.
func (tree *tree) follow() {
	defer close(tree.stopped)
	events := make([]unix.Kevent_t, 64)
	timeout := unix.NsecToTimespec(backstop.Nanoseconds())
	for {
		_, err := unix.Kevent(tree.queue, nil, events, &timeout)
		if tree.stopping.Load() || err != nil && !errors.Is(err, unix.EINTR) {
			return
		}
		if err == nil {
			tree.scan()
		}
	}
}

// candidate is a process that may belong to the tree.
type candidate struct {
	pid      int
	group    int
	identity identity
}

// scan adds to the tree every live process whose parent is in it, or that
// stayed in the root's group or session, and watches them. It returns how
// many it added.
func (tree *tree) scan() int {
	processes, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return 0
	}
	var candidates []candidate
	for index := range processes {
		process := &processes[index]
		pid := int(process.Proc.P_pid)
		if pid <= 1 || process.Proc.P_stat == zombieState || before(process.Proc.P_starttime, tree.start) {
			continue // what started before the root cannot descend from it
		}
		found, ok := identify(pid)
		if !ok {
			continue
		}
		if _, known := tree.members[found.unique]; !known {
			candidates = append(candidates, candidate{pid: pid, group: int(process.Eproc.Pgid), identity: found})
		}
	}
	added := 0
	for grown := true; grown; {
		grown = false
		for index := range candidates {
			candidate := &candidates[index]
			if candidate.pid == 0 || !tree.belongs(*candidate) {
				continue
			}
			tree.members[candidate.identity.unique] = candidate.pid
			tree.watch(candidate.pid)
			candidate.pid = 0
			grown = true
			added++
		}
	}
	return added
}

// belongs tells whether a process descends from the root, or still shares
// its group or its session (the root leads both).
func (tree *tree) belongs(candidate candidate) bool {
	if _, known := tree.members[candidate.identity.parent]; known {
		return true
	}
	if candidate.group == tree.root {
		return true
	}
	session, err := unix.Getsid(candidate.pid)
	return err == nil && session == tree.root
}

// end stops the follower, then freezes the tree until a scan finds no new
// process, and kills it: a stopped process cannot fork any more.
func (tree *tree) end() {
	tree.stopping.Store(true)
	wake := unix.Kevent_t{Ident: wakeIdent, Filter: unix.EVFILT_USER, Fflags: unix.NOTE_TRIGGER}
	_, _ = unix.Kevent(tree.queue, []unix.Kevent_t{wake}, nil, nil) // else the follower sees stopping at the next backstop
	<-tree.stopped
	defer func() { _ = unix.Close(tree.queue) }()
	for range maxRounds {
		tree.signal(unix.SIGSTOP)
		if tree.scan() == 0 {
			break
		}
	}
	tree.signal(unix.SIGKILL)
	_ = unix.Kill(-tree.root, unix.SIGKILL)
}

// signal sends a signal to every live process of the tree, checking first
// that its pid was not reused.
func (tree *tree) signal(signal unix.Signal) {
	for unique, pid := range tree.members {
		if current, ok := identify(pid); ok && current.unique == unique {
			_ = unix.Kill(pid, signal)
		}
	}
}

// before tells whether a moment comes before the reference.
func before(moment, reference unix.Timeval) bool {
	return moment.Sec < reference.Sec || moment.Sec == reference.Sec && moment.Usec < reference.Usec
}
