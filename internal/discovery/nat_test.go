package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multiaddr"

	"github.com/shadowlink/core/internal/config"
)

func mustMultiaddr(t *testing.T, s string) multiaddr.Multiaddr {
	t.Helper()
	a, err := multiaddr.NewMultiaddr(s)
	if err != nil {
		t.Fatalf("bad multiaddr %q: %v", s, err)
	}
	return a
}

func TestAddrSetKey(t *testing.T) {
	local := mustMultiaddr(t, "/ip4/192.168.1.20/tcp/9002")
	circuit := mustMultiaddr(t, "/ip4/84.32.48.211/udp/4001/quic-v1/p2p/QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN/p2p-circuit")

	// Order of input must not matter.
	a := addrSetKey([]multiaddr.Multiaddr{local, circuit})
	b := addrSetKey([]multiaddr.Multiaddr{circuit, local})
	if a != b {
		t.Errorf("addrSetKey is order-dependent: %q != %q", a, b)
	}
	if a == "" {
		t.Error("addrSetKey returned empty for non-empty input")
	}

	// Any change to the address set must change the key.
	changed := addrSetKey([]multiaddr.Multiaddr{local, circuit, mustMultiaddr(t, "/ip4/1.2.3.4/tcp/9002")})
	if changed == a {
		t.Errorf("addrSetKey did not change when an address was added")
	}
	if got := addrSetKey([]multiaddr.Multiaddr{local}); got == a {
		t.Errorf("addrSetKey did not change when circuit address was removed")
	}

	if got := addrSetKey(nil); got != "" {
		t.Errorf("addrSetKey(nil) = %q, want empty", got)
	}
}

func TestNewRelayPeerSource_ExcludesBootstrapPeers(t *testing.T) {
	s := newRelayPeerSource(config.DefaultBootstrapPeers)
	if got, want := len(s.bootstrap), len(config.DefaultBootstrapPeers); got != want {
		t.Fatalf("parsed %d bootstrap peers, want %d", got, want)
	}
	for _, raw := range config.DefaultBootstrapPeers {
		addr, err := multiaddr.NewMultiaddr(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		pi, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			t.Fatalf("parse peer info %q: %v", raw, err)
		}
		if _, ok := s.bootstrap[pi.ID]; !ok {
			t.Errorf("bootstrap peer %s missing from exclusion set", pi.ID)
		}
	}

	// Invalid entries are ignored rather than panicking.
	s2 := newRelayPeerSource([]string{"not-a-multiaddr", "/ip4/127.0.0.1/tcp/1"})
	if len(s2.bootstrap) != 0 {
		t.Errorf("invalid bootstrap entries produced %d exclusions, want 0", len(s2.bootstrap))
	}
}

func TestRelayPeerSource_NilDependencies(t *testing.T) {
	s := newRelayPeerSource(nil)
	if got := s.candidates(time.Now(), 8); len(got) != 0 {
		t.Fatalf("candidates with nil host/dht = %v, want none", got)
	}

	ch := s.peerSource(context.Background(), 8)
	if ai, ok := <-ch; ok {
		t.Fatalf("peerSource with nil host/dht yielded %v", ai)
	}
}

func TestDiscoveryOptions(t *testing.T) {
	var o discoveryOptions
	WithAutoRelay()(&o)
	WithRelayService()(&o)
	if !o.autoRelay || !o.relayService {
		t.Errorf("options not applied: %+v", o)
	}
}
