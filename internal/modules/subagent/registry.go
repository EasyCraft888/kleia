package subagent

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// running is a sub-agent of a conversation, from its delegation to the end
// of the message: it stays readable by the wait once it ended.
type running struct {
	name   string
	callID string // the delegate call
	seq    int    // the order of the delegations

	// stopCtx is cancelled to stop the sub-agent (the stop tool,
	// Handler.Cancel).
	stopCtx context.Context
	stopFn  context.CancelFunc

	// done is closed once end is set.
	done chan struct{}
	end  ending

	// Under the registry's lock.
	ended    bool
	read     bool         // returned by a wait
	stopCode errcode.Code // why it was asked to stop; the first one wins
}

// registry holds the sub-agents of each conversation, by name.
type registry struct {
	mu    sync.Mutex
	convs map[ports.ConversationID]map[string]*running
	seq   int
}

func newRegistry() *registry {
	return &registry{convs: map[ports.ConversationID]map[string]*running{}}
}

// admit checks that a sub-agent may start: its name is free and fewer than
// max sub-agents work in the conversation. A name stays taken until the
// message ends, unless its sub-agent ended and a wait returned it.
func (g *registry) admit(conv ports.ConversationID, name string, maxParallel int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.admitLocked(conv, name, maxParallel)
}

func (g *registry) admitLocked(conv ports.ConversationID, name string, maxParallel int) error {
	working := 0
	for n, r := range g.convs[conv] {
		if n == name && (!r.ended || !r.read) {
			return fmt.Errorf("delegate: a sub-agent named %s is already in this conversation, choose another name: %w",
				name, command.ErrInvalidArgs)
		}
		if !r.ended {
			working++
		}
	}
	if working >= maxParallel {
		return fmt.Errorf("%w: %d sub-agents already work in this conversation, wait for or stop one first",
			errcode.New(errcode.SubagentLimitReached, "max", strconv.Itoa(maxParallel)), working)
	}
	return nil
}

// start admits a sub-agent and registers it, atomically.
func (g *registry) start(conv ports.ConversationID, name, callID string, maxParallel int) (*running, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.admitLocked(conv, name, maxParallel); err != nil {
		return nil, err
	}
	g.seq++
	r := &running{name: name, callID: callID, seq: g.seq, done: make(chan struct{})}
	r.stopCtx, r.stopFn = context.WithCancel(context.Background())
	if g.convs[conv] == nil {
		g.convs[conv] = map[string]*running{}
	}
	g.convs[conv][name] = r
	return r, nil
}

// finish records the end of a sub-agent: it no longer counts as working.
func (g *registry) finish(r *running, end ending) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r.end = end
	r.ended = true
	close(r.done)
}

// remove forgets a sub-agent at the end of the message, unless another of
// the same name replaced it.
func (g *registry) remove(conv ports.ConversationID, r *running) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r.stopFn()
	if g.convs[conv][r.name] == r {
		delete(g.convs[conv], r.name)
	}
	if len(g.convs[conv]) == 0 {
		delete(g.convs, conv)
	}
}

// lookup finds a sub-agent of a conversation by its name.
func (g *registry) lookup(conv ports.ConversationID, name string) (*running, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.convs[conv][name]
	return r, ok
}

// stop asks a working sub-agent to stop, with the code of its end; false
// once it ended or was already asked (the first code wins).
func (g *registry) stop(r *running, code errcode.Code) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.ended || r.stopCode != "" {
		return false
	}
	r.stopCode = code
	r.stopFn()
	return true
}

// stopCode is why a sub-agent was asked to stop, "" when it was not.
func (g *registry) stopCodeOf(r *running) errcode.Code {
	g.mu.Lock()
	defer g.mu.Unlock()
	return r.stopCode
}

// byCall finds a sub-agent of a conversation by its delegate call.
func (g *registry) byCall(conv ports.ConversationID, callID string) (*running, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range g.convs[conv] {
		if r.callID == callID {
			return r, true
		}
	}
	return nil, false
}

// pick returns the named sub-agents of a conversation, or without names
// every one no wait returned yet, in the order of their delegations. An
// unknown name is invalid.
func (g *registry) pick(conv ports.ConversationID, names []string) ([]*running, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	all := g.convs[conv]
	var out []*running
	if len(names) == 0 {
		for _, r := range all {
			if !r.read {
				out = append(out, r)
			}
		}
	}
	for _, n := range names {
		r, ok := all[n]
		if !ok {
			known := make([]string, 0, len(all))
			for k := range all {
				known = append(known, k)
			}
			slices.Sort(known)
			return nil, fmt.Errorf("subagent: no sub-agent named %s in this conversation (sub-agents: %s): %w",
				n, strings.Join(known, ", "), command.ErrInvalidArgs)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *running) int { return a.seq - b.seq })
	return out, nil
}

// markRead records that a wait returned the sub-agents.
func (g *registry) markRead(list []*running) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, r := range list {
		r.read = true
	}
}
