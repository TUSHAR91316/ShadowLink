package network

import (
	"context"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shadowlink/core/internal/config"
	"github.com/shadowlink/core/internal/discovery"
)

// fallbackRecheckInterval is how often a node in direct mode looks for another exit.
const fallbackRecheckInterval = 30 * time.Second

// LocalExitFallback keeps a node that is both an entry and an exit usable when it
// is the only exit on the network. Circuits never use the local node as their own
// exit, so without this the device's own traffic would have nowhere to go.
//
// When a lookup finds no other exit, the node switches to direct mode: its own
// connections leave straight from this machine, through the same guard that
// stops peers from reaching loopback or LAN addresses. Sites then see this
// machine's IP, which is already the IP this exit sends other peers' traffic
// from. While direct, it looks for another exit in the background every
// fallbackRecheckInterval and switches back to circuits once one is found, so
// requests never wait on a DHT lookup that is known to come back empty.
type LocalExitFallback struct {
	life      context.Context
	circuit   func(ctx context.Context, network, addr string) (net.Conn, error)
	hasRemote func(ctx context.Context) bool
	direct    func(ctx context.Context, addr string) (net.Conn, error)
	onChange  func(direct bool)
	recheck   time.Duration

	isDirect atomic.Bool

	mu        sync.Mutex
	probing   bool
	lastProbe time.Time
}

// NewLocalExitFallback builds circuits through ds and falls back to direct egress.
// onChange, if non-nil, is called whenever direct mode turns on or off. onNoRelay
// is passed on to DialCircuit.
func NewLocalExitFallback(life context.Context, ds *discovery.DiscoveryService, onChange, onNoRelay func(bool)) *LocalExitFallback {
	return &LocalExitFallback{
		life: life,
		circuit: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return DialCircuit(ctx, ds, addr, onNoRelay)
		},
		hasRemote: func(ctx context.Context) bool {
			exits, err := ds.FindPeers(ctx, config.RendezvousExit)
			return err == nil && len(exits) > 0
		},
		direct:   dialDirectEgress,
		onChange: onChange,
		recheck:  fallbackRecheckInterval,
	}
}

// Dial matches the SOCKS5 / HTTP proxy dialer signature.
func (f *LocalExitFallback) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if f.isDirect.Load() {
		f.maybeRecheck()
		return f.direct(ctx, addr)
	}
	conn, err := f.circuit(ctx, network, addr)
	if errors.Is(err, ErrNoExitNodes) {
		f.setDirect(true)
		return f.direct(ctx, addr)
	}
	return conn, err
}

// Direct reports whether the node is currently sending its own traffic directly.
func (f *LocalExitFallback) Direct() bool { return f.isDirect.Load() }

func (f *LocalExitFallback) setDirect(v bool) {
	if f.isDirect.Swap(v) == v {
		return
	}
	f.mu.Lock()
	f.lastProbe = time.Now()
	f.mu.Unlock()
	if v {
		if torEgressAddress() != "" {
			log.Printf("No other exit node is online — this device's own traffic now leaves from this node through Tor egress. Looking for other exits every %s.", f.recheck)
		} else {
			log.Printf("No other exit node is online — this device's own traffic now leaves directly from this exit, so sites see your IP. Looking for other exits every %s.", f.recheck)
		}
	} else {
		log.Printf("Found another exit node — routing this device's traffic through circuits again")
	}
	if f.onChange != nil {
		f.onChange(v)
	}
}

// maybeRecheck starts one background exit lookup if the last one is old enough.
func (f *LocalExitFallback) maybeRecheck() {
	f.mu.Lock()
	if f.probing || time.Since(f.lastProbe) < f.recheck {
		f.mu.Unlock()
		return
	}
	f.probing = true
	f.lastProbe = time.Now()
	f.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(f.life, config.PeerLookupTimeout+5*time.Second)
		defer cancel()
		found := f.hasRemote(ctx)
		f.mu.Lock()
		f.probing = false
		f.mu.Unlock()
		if found {
			f.setDirect(false)
		}
	}()
}

// dialDirectEgress connects to addr from this machine, as the exit handler would.
// The destination is stripped from errors so it never reaches logs or the GUI.
func dialDirectEgress(ctx context.Context, addr string) (net.Conn, error) {
	if err := validateTarget(addr); err != nil {
		return nil, err
	}
	conn, err := dialEgress(ctx, addr)
	if err != nil {
		return nil, errors.New("direct connection failed: " + redactTarget(err, addr))
	}
	return conn, nil
}
