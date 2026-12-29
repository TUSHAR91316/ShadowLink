package network

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	libp2pnet "github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/net/proxy"

	"github.com/shadowlink/core/internal/config"
	"github.com/shadowlink/core/internal/crypto"
	"github.com/shadowlink/core/internal/discovery"
	"github.com/shadowlink/core/internal/pipe"
)

// newNode starts a local node without joining any network.
func newNode(t *testing.T) *discovery.DiscoveryService {
	t.Helper()
	ds, err := discovery.NewDiscoveryService(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ds.Host.Close() })
	return ds
}

// serve makes ds answer streams under role and counts them.
func serve(t *testing.T, ds *discovery.DiscoveryService, role string) *atomic.Int32 {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var streams atomic.Int32
	ds.Host.SetStreamHandler(config.ProtocolID, func(s libp2pnet.Stream) {
		streams.Add(1)
		HandleStream(ctx, s, role, ds)
	})
	return &streams
}

func infos(nodes ...*discovery.DiscoveryService) []peer.AddrInfo {
	var out []peer.AddrInfo
	for _, n := range nodes {
		out = append(out, peer.AddrInfo{ID: n.Host.ID(), Addrs: n.Host.Addrs()})
	}
	return out
}

// know tells the entry which peers exist. A relay also needs the exit's address,
// which it would normally find in the DHT.
func know(entry *discovery.DiscoveryService, relays, exits []*discovery.DiscoveryService) {
	entry.SetPeers(config.RendezvousRelay, infos(relays...))
	entry.SetPeers(config.RendezvousExit, infos(exits...))
	for _, r := range relays {
		for _, e := range infos(exits...) {
			r.Host.Peerstore().AddAddrs(e.ID, e.Addrs, time.Hour)
		}
	}
}

func hasPeer(t *testing.T, ds *discovery.DiscoveryService, rendezvous string, id peer.ID) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peers, err := ds.FindPeers(ctx, rendezvous)
	if err != nil {
		return false
	}
	for _, p := range peers {
		if p.ID == id {
			return true
		}
	}
	return false
}

// egressTo routes every exit dial to addr, or fails it when addr is empty.
func egressTo(t *testing.T, d proxy.Dialer) {
	t.Helper()
	t.Setenv(torEgressEnvVar, "direct") // the egress itself counts as healthy
	setTorDialerForTest(d)
	t.Cleanup(func() { setTorDialerForTest(nil) })
}

type dialerFunc func(network, addr string) (net.Conn, error)

func (f dialerFunc) Dial(network, addr string) (net.Conn, error) { return f(network, addr) }

// upperServer reads until the client finishes sending, then answers.
func upperServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if req, err := io.ReadAll(c); err == nil {
					_, _ = c.Write(bytes.ToUpper(req))
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// TestDialCircuit_ThroughRelay sends data over a real entry → relay → exit
// circuit. The server answers only after the client's half-close arrives, so
// that signal must cross all hops too.
func TestDialCircuit_ThroughRelay(t *testing.T) {
	server := upperServer(t)
	var asked atomic.Value
	egressTo(t, dialerFunc(func(network, addr string) (net.Conn, error) {
		asked.Store(addr)
		return net.Dial(network, server)
	}))
	entry, relay, exit := newNode(t), newNode(t), newNode(t)
	relayed := serve(t, relay, config.RoleRelay)
	serve(t, exit, config.RoleExit)
	know(entry, []*discovery.DiscoveryService{relay}, []*discovery.DiscoveryService{exit})

	noRelay := true
	conn, err := DialCircuit(context.Background(), entry, "site.example:80", func(v bool) { noRelay = v })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	msg := bytes.Repeat([]byte("shadowlink "), 40_000) // several frames
	if _, err := conn.Write(msg); err != nil {
		t.Fatal(err)
	}
	if err := pipe.CloseWrite(conn); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(conn)
	if err != nil || !bytes.Equal(got, bytes.ToUpper(msg)) {
		t.Fatalf("read %d bytes, err %v; want %d", len(got), err, len(msg))
	}
	if asked.Load() != "site.example:80" {
		t.Errorf("exit dialled %v", asked.Load())
	}
	if noRelay || relayed.Load() != 1 {
		t.Errorf("noRelay=%v, streams through relay=%d", noRelay, relayed.Load())
	}
	if len(entry.Host.Network().ConnsToPeer(exit.Host.ID())) != 0 {
		t.Error("entry connected to the exit itself, revealing its IP")
	}
}

// TestDialCircuit_RelayCannotPoseAsExit: a relay that answers the exit handshake
// itself must be rejected before it learns the destination.
func TestDialCircuit_RelayCannotPoseAsExit(t *testing.T) {
	entry, relay, exit := newNode(t), newNode(t), newNode(t)
	exitStreams := serve(t, exit, config.RoleExit)
	gotTarget := make(chan bool, 1)
	relay.Host.SetStreamHandler(config.ProtocolID, func(s libp2pnet.Stream) {
		defer s.Close()
		bs := &bufferedStream{Stream: s, r: bufio.NewReader(s)}
		_, _ = readLineRaw(bs) // EXTEND
		_, _ = readLineRaw(bs) // exit ID
		key, err := crypto.RespondECDHWithInfo(bs, config.HKDFInfoRelay)
		if err != nil {
			return
		}
		tunnel := newLibP2PConn(streamAdapter{bs}, key, false)
		_, _ = readLineRaw(tunnel) // CONNECT
		exitKey, err := crypto.RespondSignedECDH(tunnel, config.HKDFInfoExit, relay.Host.Peerstore().PrivKey(relay.Host.ID()))
		if err != nil {
			return
		}
		_, err = readTargetRecord(newLibP2PConn(tunnel, exitKey, false))
		gotTarget <- err == nil
	})
	know(entry, []*discovery.DiscoveryService{relay}, []*discovery.DiscoveryService{exit})

	_, err := DialCircuit(context.Background(), entry, "bank.example:443", func(bool) {})
	if !errors.Is(err, crypto.ErrPeerNotAuthentic) {
		t.Fatalf("err = %v, want ErrPeerNotAuthentic", err)
	}
	if <-gotTarget {
		t.Error("the relay learned the destination")
	}

	// The relay is evicted now. The next dial must still not skip the relay hop.
	if _, err := DialCircuit(context.Background(), entry, "bank.example:443", func(bool) {}); !errors.Is(err, ErrNoWorkingRelay) {
		t.Errorf("second dial: err = %v, want ErrNoWorkingRelay", err)
	}
	if exitStreams.Load() != 0 {
		t.Error("the entry went straight to the exit")
	}
}

// TestDialCircuit_NoRelayOnline: with no relay at all the exit is used directly,
// and the UI is told.
func TestDialCircuit_NoRelayOnline(t *testing.T) {
	server := upperServer(t)
	egressTo(t, dialerFunc(func(network, _ string) (net.Conn, error) { return net.Dial(network, server) }))
	entry, exit := newNode(t), newNode(t)
	serve(t, exit, config.RoleExit)
	know(entry, nil, []*discovery.DiscoveryService{exit})

	noRelay := false
	conn, err := DialCircuit(context.Background(), entry, "site.example:80", func(v bool) { noRelay = v })
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if !noRelay {
		t.Error("the missing relay hop was not reported")
	}
}

// TestDialCircuit_DeadSiteKeepsExit: one unreachable site must not evict exits.
func TestDialCircuit_DeadSiteKeepsExit(t *testing.T) {
	egressTo(t, dialerFunc(func(string, string) (net.Conn, error) { return nil, errors.New("refused") }))
	entry, relay, exit := newNode(t), newNode(t), newNode(t)
	serve(t, relay, config.RoleRelay)
	serve(t, exit, config.RoleExit)
	know(entry, []*discovery.DiscoveryService{relay}, []*discovery.DiscoveryService{exit})

	_, err := DialCircuit(context.Background(), entry, "dead.example:80", func(bool) {})
	if !errors.Is(err, errTargetFailed) {
		t.Fatalf("err = %v, want errTargetFailed", err)
	}
	if !hasPeer(t, entry, config.RendezvousExit, exit.Host.ID()) || !hasPeer(t, entry, config.RendezvousRelay, relay.Host.ID()) {
		t.Error("a dead site got a healthy peer evicted")
	}
}

// TestDialCircuit_ExitWithoutTor: an exit whose Tor proxy is down must say so,
// and be evicted.
func TestDialCircuit_ExitWithoutTor(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(torEgressEnvVar, ln.Addr().String())
	_ = ln.Close() // nothing listens there now
	setTorDialerForTest(dialerFunc(func(string, string) (net.Conn, error) { return nil, errors.New("proxy down") }))
	t.Cleanup(func() { setTorDialerForTest(nil) })

	entry, relay, exit := newNode(t), newNode(t), newNode(t)
	serve(t, relay, config.RoleRelay)
	serve(t, exit, config.RoleExit)
	know(entry, []*discovery.DiscoveryService{relay}, []*discovery.DiscoveryService{exit})

	if _, err := DialCircuit(context.Background(), entry, "site.example:80", func(bool) {}); !errors.Is(err, errEgressDown) {
		t.Fatalf("err = %v, want errEgressDown", err)
	}
	if hasPeer(t, entry, config.RendezvousExit, exit.Host.ID()) {
		t.Error("an exit without internet access stayed cached")
	}
}

// TestDialCircuit_SilentPeerDoesNotUseWholeBudget: a relay that accepts the
// connection but never answers must leave time for a working one.
func TestDialCircuit_SilentPeerDoesNotUseWholeBudget(t *testing.T) {
	server := upperServer(t)
	egressTo(t, dialerFunc(func(network, _ string) (net.Conn, error) { return net.Dial(network, server) }))
	entry, silent, relay, exit := newNode(t), newNode(t), newNode(t), newNode(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	silent.Host.SetStreamHandler(config.ProtocolID, func(s libp2pnet.Stream) { <-release; _ = s.Reset() })
	serve(t, relay, config.RoleRelay)
	serve(t, exit, config.RoleExit)
	know(entry, []*discovery.DiscoveryService{silent, relay}, []*discovery.DiscoveryService{exit})

	ctx, cancel := context.WithTimeout(context.Background(), config.DefaultConnectionTimeout)
	defer cancel()
	paths := relayPaths(infos(silent, relay), infos(exit)) // the silent one first
	conn, err := dialViaRelay(ctx, entry, paths, "site.example:80")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
}

// TestDialViaRelay_OneRelayManyDeadExits: dead exits must be evicted, and must not
// get the only relay dropped before the good exit is tried.
func TestDialViaRelay_OneRelayManyDeadExits(t *testing.T) {
	server := upperServer(t)
	egressTo(t, dialerFunc(func(network, _ string) (net.Conn, error) { return net.Dial(network, server) }))
	entry, relay, good := newNode(t), newNode(t), newNode(t)
	dead := []*discovery.DiscoveryService{newNode(t), newNode(t)}
	serve(t, relay, config.RoleRelay)
	serve(t, good, config.RoleExit)
	exits := append(dead, good) // the dead ones first
	know(entry, []*discovery.DiscoveryService{relay}, exits)
	for _, d := range dead {
		_ = d.Host.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), config.DefaultConnectionTimeout)
	defer cancel()
	conn, err := dialViaRelay(ctx, entry, relayPaths(infos(relay), []peer.AddrInfo{
		{ID: dead[0].Host.ID()}, {ID: dead[1].Host.ID()}, {ID: good.Host.ID()},
	}), "site.example:80")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	for _, d := range dead {
		if hasPeer(t, entry, config.RendezvousExit, d.Host.ID()) {
			t.Error("a dead exit stayed cached")
		}
	}
	if !hasPeer(t, entry, config.RendezvousRelay, relay.Host.ID()) {
		t.Error("the only relay was evicted")
	}
}

func TestRelayPaths(t *testing.T) {
	mk := func(ids ...string) (out []peer.AddrInfo) {
		for _, id := range ids {
			out = append(out, peer.AddrInfo{ID: peer.ID(id)})
		}
		return out
	}
	paths := relayPaths(mk("a", "b"), mk("a", "b", "c"))
	if len(paths) != 4 {
		t.Fatalf("got %d paths, want 4", len(paths))
	}
	seen := map[[2]peer.ID]bool{}
	for _, p := range paths {
		if p.relay.ID == p.exit.ID {
			t.Errorf("%s is both relay and exit", p.relay.ID)
		}
		seen[[2]peer.ID{p.relay.ID, p.exit.ID}] = true
	}
	if len(seen) != 4 {
		t.Error("a path is repeated")
	}
	if len(relayPaths(mk("a"), mk("a"))) != 0 {
		t.Error("one node cannot be both hops")
	}
}
