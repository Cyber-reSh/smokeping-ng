package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/apperr"
)

// names holds the addresses of named hosts for the ping probe. A fresh address is taken without a question. Once it is
// no longer fresh, the round asks the name server again. An answer that the name does not exist ends the name. When
// the name server itself gives no answer, the round goes to the last known address, so that an outage of the name
// server does not look like an outage of every named host.
type names struct {
	lookup    func(ctx context.Context, host string) ([]net.IPAddr, error) // nil asks the resolver of the system
	now       func() time.Time                                             // nil takes the clock of the system
	leastWait time.Duration                                                // 0 takes leastNameWait

	mu        sync.Mutex
	known     map[string]*knownAddress
	open      map[string]*question
	nextPrune time.Time
}

type knownAddress struct {
	ip     net.IP
	fresh  time.Time // until then no question is needed
	failed bool      // the latest question found no answer
}

// question is one lookup that runs. Rounds of the same name share it.
type question struct {
	done chan struct{}
	ip   net.IP
	err  error // host_unresolvable, or errNoAnswer
}

// errNoAnswer says that the name server was silent or failed, which says nothing about the name.
var errNoAnswer = errors.New("the name server gave no answer")

const (
	// leastNameWait is the shortest time a round with a known address waits for a new one; opts.Timeout may extend it.
	leastNameWait = time.Second
	// namesPruneEvery is the shortest pause between two searches for names nobody asks for any more.
	namesPruneEvery = time.Minute
)

func (n *names) time() time.Time {
	if n.now != nil {
		return n.now()
	}
	return time.Now()
}

// resolve returns the first address of the host that belongs to the IP version (0: any), and a notice when the
// address is the last known one because the name server gives no answer.
func (n *names) resolve(ctx context.Context, host string, version int, opts Options) (ip net.IP, notice string, err error) {
	key := host + "|" + strconv.Itoa(version)
	now := n.time()
	n.mu.Lock()
	n.prune(now, opts)
	var last net.IP
	if k := n.known[key]; k != nil {
		if now.Before(k.fresh) {
			n.mu.Unlock()
			return k.ip, "", nil
		}
		if now.Before(k.fresh.Add(opts.LastKnownFor)) {
			last = k.ip
		}
	}
	q := n.open[key]
	if q == nil {
		q = n.ask(ctx, key, host, version, opts)
	}
	n.mu.Unlock()

	// Without a known address the round needs the answer. With one it waits briefly; an answer that comes later
	// counts for the next round.
	var late <-chan time.Time
	if last != nil {
		least := n.leastWait
		if least == 0 {
			least = leastNameWait
		}
		t := time.NewTimer(max(opts.Timeout, least))
		defer t.Stop()
		late = t.C
	}
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-late:
		n.mu.Lock()
		defer n.mu.Unlock()
		if k := n.known[key]; k != nil && k.failed {
			notice = lastKnownNotice(host, last)
		}
		return last, notice, nil
	case <-q.done:
	}
	switch {
	case q.err == nil:
		return q.ip, "", nil
	case !errors.Is(q.err, errNoAnswer):
		return nil, "", q.err
	case last != nil:
		return last, lastKnownNotice(host, last), nil
	}
	return nil, "", apperr.New("host_unresolvable",
		fmt.Sprintf("The name %q could not be resolved to an IP address, because the name server gave no answer.", host),
		"Check that the machine that measures reaches its name server and that its DNS settings are correct.")
}

func lastKnownNotice(host string, ip net.IP) string {
	return fmt.Sprintf("The name server gives no answer for %q, so the pings go to its last known address %s. "+
		"Check that the machine that measures reaches its name server.", host, ip)
}

// ask starts a lookup that outlives the round, so that a late answer is kept. The caller holds n.mu.
func (n *names) ask(ctx context.Context, key, host string, version int, opts Options) *question {
	q := &question{done: make(chan struct{})}
	if n.open == nil {
		n.open = map[string]*question{}
	}
	n.open[key] = q
	lookup := n.lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	go func() {
		c, cancel := context.WithoutCancel(ctx), context.CancelFunc(func() {})
		if opts.ResolveTimeout > 0 {
			c, cancel = context.WithTimeout(c, opts.ResolveTimeout)
		}
		defer cancel()
		addrs, err := lookup(c, host)
		q.ip, q.err = choose(host, version, addrs, err)
		now := n.time()
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.known == nil {
			n.known = map[string]*knownAddress{}
		}
		switch {
		case q.err == nil:
			n.known[key] = &knownAddress{ip: q.ip, fresh: now.Add(opts.ResolveCacheTTL)}
		case !errors.Is(q.err, errNoAnswer):
			delete(n.known, key)
		default:
			if k := n.known[key]; k != nil {
				k.failed = true
			}
		}
		delete(n.open, key)
		close(q.done)
	}()
	return q
}

// choose reads the answer of a lookup: the first address of the wanted version, or why there is none.
func choose(host string, version int, addrs []net.IPAddr, err error) (net.IP, error) {
	if err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return nil, apperr.New("host_unresolvable",
				fmt.Sprintf("The name %q could not be resolved to an IP address.", host),
				"Check the spelling of the name and the DNS settings of the machine running Smokeping-ng.")
		}
		return nil, errNoAnswer
	}
	for _, a := range addrs {
		if matches(a.IP, version) {
			return a.IP, nil
		}
	}
	return nil, apperr.New("host_unresolvable",
		fmt.Sprintf("The name %q has no %s address.", host, familyName(version)),
		"Set the IP version of the check to auto, or check the DNS records of the name.")
}

// prune forgets addresses that are too old even for an outage, so names of removed checks do not pile up. The caller
// holds n.mu.
func (n *names) prune(now time.Time, opts Options) {
	if now.Before(n.nextPrune) {
		return
	}
	n.nextPrune = now.Add(max(opts.ResolveCacheTTL, namesPruneEvery))
	for key, k := range n.known {
		if !now.Before(k.fresh.Add(opts.LastKnownFor)) {
			delete(n.known, key)
		}
	}
}
