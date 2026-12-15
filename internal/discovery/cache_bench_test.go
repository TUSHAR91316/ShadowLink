package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multiaddr"
)

// BenchmarkFindPeers_CacheHit measures the fast path used by every SOCKS5
// connection while a peer list is cached: a read lock plus a defensive copy.
func BenchmarkFindPeers_CacheHit(b *testing.B) {
	addr := multiaddr.StringCast("/ip4/127.0.0.1/tcp/9000")
	peers := make([]peer.AddrInfo, 8)
	for i := range peers {
		peers[i] = peer.AddrInfo{ID: peer.ID("peer-" + string(rune('a'+i))), Addrs: []multiaddr.Multiaddr{addr}}
	}

	rendezvous := "shadowlink-v2-relay"
	ds := &DiscoveryService{
		peerCache: map[string]peerCacheEntry{
			rendezvous: {peers: peers, timestamp: time.Now()},
		},
	}
	ctx := context.Background()

	// Keep the entry fresh for the whole benchmark run.
	stop := time.AfterFunc(40*time.Second, func() {})
	defer stop.Stop()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := ds.FindPeers(ctx, rendezvous)
		if err != nil {
			b.Fatalf("FindPeers: %v", err)
		}
		if len(got) != len(peers) {
			b.Fatalf("got %d peers, want %d", len(got), len(peers))
		}
	}
}
