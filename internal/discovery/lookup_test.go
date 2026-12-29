package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/routing"

	"github.com/shadowlink/core/internal/config"
)

func newLoopbackService(t *testing.T, mode dht.ModeOpt) *DiscoveryService {
	t.Helper()
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatalf("libp2p.New: %v", err)
	}
	t.Cleanup(func() { _ = h.Close() })
	d, err := dht.New(context.Background(), h, dht.Mode(mode))
	if err != nil {
		t.Fatalf("dht.New: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return &DiscoveryService{Host: h, DHT: d}
}

// newJoinedService returns a client whose DHT consists of the returned server.
func newJoinedService(t *testing.T) (client, server *DiscoveryService) {
	t.Helper()
	server = newLoopbackService(t, dht.ModeServer)
	client = newLoopbackService(t, dht.ModeClient)
	if err := client.Host.Connect(t.Context(), peer.AddrInfo{ID: server.Host.ID(), Addrs: server.Host.Addrs()}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := client.DHT.RoutingTable().TryAddPeer(server.Host.ID(), true, false); err != nil {
		t.Fatalf("TryAddPeer: %v", err)
	}
	return client, server
}

// announce stores ds's own provider record. The error is expected: the test
// server knows no other DHT server to send the record to.
func announce(t *testing.T, ds *DiscoveryService, rendezvous string) {
	t.Helper()
	_, _ = routing.NewRoutingDiscovery(ds.DHT).Advertise(t.Context(), rendezvous)
}

func wantPeers(t *testing.T, ds *DiscoveryService, rendezvous string, want int) {
	t.Helper()
	got, err := ds.FindPeers(t.Context(), rendezvous)
	if err != nil {
		t.Fatalf("FindPeers(%q): %v", rendezvous, err)
	}
	if len(got) != want {
		t.Fatalf("FindPeers(%q) found %d peers, want %d", rendezvous, len(got), want)
	}
}

func TestFindPeers_CachesEmptyResultOnlyForRelays(t *testing.T) {
	client, server := newJoinedService(t)
	wantPeers(t, client, config.RendezvousRelay, 0)
	wantPeers(t, client, config.RendezvousExit, 0)

	// Only a new lookup can see these records.
	announce(t, server, config.RendezvousRelay)
	announce(t, server, config.RendezvousExit)
	wantPeers(t, client, config.RendezvousRelay, 0)
	wantPeers(t, client, config.RendezvousExit, 1)

	// The cached empty result expires like any other.
	client.peerCache[config.RendezvousRelay] = peerCacheEntry{timestamp: time.Now().Add(-peerCacheTTL)}
	wantPeers(t, client, config.RendezvousRelay, 1)
}

func TestFindPeers_EmptyRoutingTableIsNotCached(t *testing.T) {
	ds := newLoopbackService(t, dht.ModeClient)
	wantPeers(t, ds, config.RendezvousRelay, 0)
	if _, cached := ds.peerCache[config.RendezvousRelay]; cached {
		t.Error("empty result of a node that has not joined the DHT was cached")
	}
}

func TestFindPeers_EvictionTriggersNewLookup(t *testing.T) {
	client, server := newJoinedService(t)
	dead := makeTestPeer(t, "QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN", "/ip4/127.0.0.1/tcp/9001")
	client.SetPeers(config.RendezvousRelay, []peer.AddrInfo{dead})
	announce(t, server, config.RendezvousRelay)

	client.InvalidatePeer(config.RendezvousRelay, dead.ID)
	got, err := client.FindPeers(t.Context(), config.RendezvousRelay)
	if err != nil {
		t.Fatalf("FindPeers: %v", err)
	}
	if len(got) != 1 || got[0].ID != server.Host.ID() {
		t.Fatalf("FindPeers after eviction = %v, want the announced relay %s", got, server.Host.ID())
	}
}

func TestSeenRecently(t *testing.T) {
	p := makeTestPeer(t, "QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN", "/ip4/127.0.0.1/tcp/9001")
	ds := &DiscoveryService{}

	ds.SetPeers(config.RendezvousRelay, nil)
	if ds.SeenRecently(config.RendezvousRelay) {
		t.Error("seen without any peer ever found")
	}

	ds.SetPeers(config.RendezvousRelay, []peer.AddrInfo{p})
	ds.InvalidatePeer(config.RendezvousRelay, p.ID)
	if !ds.SeenRecently(config.RendezvousRelay) {
		t.Error("eviction reset SeenRecently")
	}
	ds.SetPeers(config.RendezvousRelay, nil)
	if !ds.SeenRecently(config.RendezvousRelay) {
		t.Error("a later empty lookup reset SeenRecently")
	}
	if ds.SeenRecently(config.RendezvousExit) {
		t.Error("relays counted as exits")
	}

	ds.lastSeen[config.RendezvousRelay] = time.Now().Add(-seenWindow)
	if ds.SeenRecently(config.RendezvousRelay) {
		t.Error("still seen after seenWindow")
	}
}
