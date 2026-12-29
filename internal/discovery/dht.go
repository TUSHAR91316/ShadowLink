package discovery

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	routing2 "github.com/libp2p/go-libp2p/core/routing"
	"github.com/libp2p/go-libp2p/p2p/discovery/routing"
	"github.com/libp2p/go-libp2p/p2p/host/autorelay"
	"github.com/multiformats/go-multiaddr"
	"golang.org/x/sync/singleflight"

	"github.com/shadowlink/core/internal/config"
)

// peerCacheTTL is the duration for which discovered DHT peers are cached.
// Caching eliminates expensive DHT round-trips for consecutive SOCKS5 connections.
const peerCacheTTL = 45 * time.Second

// seenWindow is how long SeenRecently remembers that a lookup found peers.
const seenWindow = 10 * time.Minute

// ─── NAT traversal (AutoRelay / hole punching) ───────────────────────────────

const (
	// relayCandidateLimit caps how many relay candidates are offered to
	// AutoRelay per request. AutoRelay only keeps two relays; a few extra cover
	// peers that do not speak circuit v2 or refuse reservations without
	// connecting to a large slice of the routing table.
	relayCandidateLimit = 8

	// relayCandidateCooldown is how long a peer offered as a relay candidate is
	// skipped before it may be suggested again. AutoRelay applies its own
	// one-hour backoff to peers that refuse reservations; this shorter window
	// just rotates through the routing table across consecutive requests.
	relayCandidateCooldown = 10 * time.Minute

	// relayRefreshCooldown rate-limits background routing-table refreshes when
	// the table cannot supply candidates.
	relayRefreshCooldown = 2 * time.Minute
)

// DiscoveryOption configures optional discovery behaviour on NewDiscoveryService.
type DiscoveryOption func(*discoveryOptions)

type discoveryOptions struct {
	autoRelay    bool
	relayService bool
	identityFile string
}

// WithAutoRelay enables libp2p AutoRelay backed by circuit-v2 relays discovered
// through the DHT routing table. A node behind NAT obtains /p2p-circuit
// addresses and re-announces them in its DHT rendezvous records, so remote
// peers can reach it without port forwarding. Intended for relay and exit
// nodes, which must accept inbound streams.
func WithAutoRelay() DiscoveryOption {
	return func(o *discoveryOptions) { o.autoRelay = true }
}

// WithRelayService runs libp2p's circuit-v2 relay service when the host detects
// that it is publicly reachable, letting this node serve as a NAT-traversal
// relay for other peers. Intended for relay nodes.
func WithRelayService() DiscoveryOption {
	return func(o *discoveryOptions) { o.relayService = true }
}

// relayPeerSource supplies AutoRelay with relay candidates from the Kad-DHT
// routing table. Public IPFS/Kubo nodes that populate the DHT commonly run the
// circuit-v2 relay service and grant reservations, which gives a NAT'd node a
// publicly reachable /p2p-circuit address without dedicated relay
// infrastructure.
type relayPeerSource struct {
	mu          sync.Mutex
	host        host.Host
	dht         *dht.IpfsDHT
	bootstrap   map[peer.ID]struct{}
	tried       map[peer.ID]time.Time
	lastRefresh time.Time
}

func newRelayPeerSource(bootstrapPeers []string) *relayPeerSource {
	s := &relayPeerSource{
		bootstrap: make(map[peer.ID]struct{}, len(bootstrapPeers)),
		tried:     make(map[peer.ID]time.Time),
	}
	for _, raw := range bootstrapPeers {
		addr, err := multiaddr.NewMultiaddr(raw)
		if err != nil {
			continue
		}
		pi, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			continue
		}
		// The public bootstrap nodes advertise circuit v2 but refuse relay
		// reservations, so never offer them as relay candidates.
		s.bootstrap[pi.ID] = struct{}{}
	}
	return s
}

// bind attaches the host and DHT once libp2p.New has constructed them. It is
// called from the Routing callback, before AutoRelay's background worker can
// invoke the peer source.
func (s *relayPeerSource) bind(h host.Host, d *dht.IpfsDHT) {
	s.mu.Lock()
	s.host = h
	s.dht = d
	s.mu.Unlock()
}

// peerSource implements autorelay.PeerSource.
func (s *relayPeerSource) peerSource(ctx context.Context, num int) <-chan peer.AddrInfo {
	out := make(chan peer.AddrInfo, relayCandidateLimit)
	go func() {
		defer close(out)
		if num <= 0 {
			return
		}
		if num > relayCandidateLimit {
			num = relayCandidateLimit
		}
		for _, ai := range s.candidates(time.Now(), num) {
			select {
			case out <- ai:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// candidates picks up to limit untried, non-bootstrap routing-table peers.
func (s *relayPeerSource) candidates(now time.Time, limit int) []peer.AddrInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.dht == nil {
		return nil
	}
	rt := s.dht.RoutingTable()
	if rt == nil {
		return nil
	}

	ids := rt.ListPeers()
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	for id, at := range s.tried {
		if now.Sub(at) >= relayCandidateCooldown {
			delete(s.tried, id)
		}
	}

	self := s.host.ID()
	ps := s.host.Peerstore()
	out := make([]peer.AddrInfo, 0, limit)
	for _, id := range ids {
		if len(out) >= limit {
			break
		}
		if id == self {
			continue
		}
		if _, isBootstrap := s.bootstrap[id]; isBootstrap {
			continue
		}
		if _, tried := s.tried[id]; tried {
			continue
		}
		addrs := ps.Addrs(id)
		if len(addrs) == 0 {
			continue
		}
		s.tried[id] = now
		out = append(out, peer.AddrInfo{ID: id, Addrs: addrs})
	}

	if len(out) == 0 && now.Sub(s.lastRefresh) >= relayRefreshCooldown {
		// The routing table cannot supply fresh candidates (empty or all
		// recently tried). Refresh it asynchronously so a later request sees
		// newly discovered peers.
		s.lastRefresh = now
		go func(d *dht.IpfsDHT) { <-d.RefreshRoutingTable() }(s.dht)
	}
	return out
}

// peerCacheEntry with no peers is a cached empty result.
type peerCacheEntry struct {
	peers     []peer.AddrInfo
	timestamp time.Time
}

// DiscoveryService wraps a libp2p host and a Kademlia DHT for peer discovery.
type DiscoveryService struct {
	Host         host.Host
	DHT          *dht.IpfsDHT
	ctx          context.Context // service lifetime; parents coalesced DHT lookups
	peerCache    map[string]peerCacheEntry
	lastSeen     map[string]time.Time // last non-empty lookup; kept apart from peerCache so eviction cannot reset it
	cacheMutex   sync.RWMutex         // guards peerCache and lastSeen
	requestGroup singleflight.Group
	advertiseMu  sync.Mutex // serialises DHT provides for this node
}

// NewDiscoveryService initialises a new libp2p host, bootstraps the Kad DHT,
// and optionally connects to a list of well-known bootstrap peers.
//
// Pass listenPort=0 to let the OS assign a free port (recommended for mobile).
// Pass bootstrapPeers=nil to skip bootstrap (useful for unit tests).
// Options enable NAT traversal for nodes that accept inbound connections
// (WithAutoRelay, WithRelayService) and keep their peer ID across restarts
// (WithIdentityFile).
func NewDiscoveryService(ctx context.Context, listenPort int, bootstrapPeers []string, opts ...DiscoveryOption) (*DiscoveryService, error) {
	var cfg discoveryOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	listenAddr := fmt.Sprintf("/ip4/0.0.0.0/tcp/%d", listenPort)

	var idht *dht.IpfsDHT
	relaySource := newRelayPeerSource(bootstrapPeers)

	hostOpts := []libp2p.Option{
		libp2p.ListenAddrStrings(listenAddr),
		// Hole punching upgrades relayed connections to direct ones, cutting
		// latency and relay load. Both sides of a connection take part, so
		// every node enables it.
		libp2p.EnableHolePunching(),
		libp2p.Routing(func(h host.Host) (routing2.PeerRouting, error) {
			var err error
			// ModeAuto dynamically adjusts between DHT client and full routing server,
			// saving significant CPU and battery on client devices behind NAT.
			idht, err = dht.New(ctx, h, dht.Mode(dht.ModeAuto))
			relaySource.bind(h, idht)
			return idht, err
		}),
	}

	if cfg.identityFile != "" {
		key, err := loadOrCreateIdentity(cfg.identityFile)
		if err != nil {
			return nil, err
		}
		hostOpts = append(hostOpts, libp2p.Identity(key))
	}
	if cfg.autoRelay || cfg.relayService {
		// Try to open a port on the router automatically (UPnP / NAT-PMP).
		// No manual port forwarding: when this succeeds the node becomes
		// directly reachable and AutoRelay is no longer needed; when it fails
		// the relay reservation path below takes over.
		hostOpts = append(hostOpts, libp2p.NATPortMap())
		log.Printf("Automatic port mapping enabled (UPnP / NAT-PMP)")
	}
	if cfg.autoRelay {
		hostOpts = append(hostOpts, libp2p.EnableAutoRelayWithPeerSource(
			relaySource.peerSource,
			autorelay.WithNumRelays(2),
			autorelay.WithMinCandidates(2),
			autorelay.WithMaxCandidates(relayCandidateLimit),
		))
		log.Printf("AutoRelay enabled: obtaining /p2p-circuit addresses through DHT-discovered relays")
	}
	if cfg.relayService {
		hostOpts = append(hostOpts, libp2p.EnableRelayService())
		log.Printf("Circuit relay service enabled (active when publicly reachable)")
	}

	h, err := libp2p.New(hostOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create libp2p host: %w", err)
	}

	if idht == nil {
		_ = h.Close()
		return nil, fmt.Errorf("libp2p host created without a DHT router")
	}

	log.Printf("Host created: ID=%s, listening on %s", h.ID(), listenAddr)

	// Connect to bootstrap peers concurrently with bounded timeout for fast startup.
	if len(bootstrapPeers) > 0 {
		connectToBootstrapPeers(ctx, h, bootstrapPeers)
	}

	if err := idht.Bootstrap(ctx); err != nil {
		_ = h.Close() // release the listen port instead of leaking the host
		return nil, fmt.Errorf("DHT bootstrap failed: %w", err)
	}

	return &DiscoveryService{
		Host:      h,
		DHT:       idht,
		ctx:       ctx,
		peerCache: make(map[string]peerCacheEntry),
	}, nil
}

// connectToBootstrapPeers dials all bootstrap peers in parallel with a 10s timeout
// so unreachable or slow peers do not delay overall node startup.
func connectToBootstrapPeers(ctx context.Context, h host.Host, bootstrapPeers []string) {
	bootCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for _, peerAddr := range bootstrapPeers {
		addr, err := multiaddr.NewMultiaddr(peerAddr)
		if err != nil {
			log.Printf("Invalid bootstrap multiaddr %q: %v", peerAddr, err)
			continue
		}
		peerinfo, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			log.Printf("Invalid peerinfo %q: %v", peerAddr, err)
			continue
		}

		wg.Add(1)
		go func(pi peer.AddrInfo) {
			defer wg.Done()
			if err := h.Connect(bootCtx, pi); err != nil {
				log.Printf("Failed to connect to bootstrap node %s: %v", pi.ID, err)
			} else {
				log.Printf("Connected to bootstrap node: %s", pi.ID)
			}
		}(*peerinfo)
	}
	wg.Wait()
}

// Announce registers this node under a rendezvous string in the DHT,
// making it discoverable by peers calling FindPeers with the same string.
//
// DHT provider records expire, so after the first attempt Announce keeps
// re-advertising in the background until ctx is cancelled: shortly before each
// record's TTL lapses, or every config.AnnounceRetryInterval after a failure
// (e.g. an empty routing table right after startup). A NAT'd node also
// re-advertises as soon as its advertised addresses change — when AutoRelay
// supplies /p2p-circuit addresses or a public address appears through
// automatic port mapping — so its provider record carries a dialable address
// instead of only local ones. The returned error is that of the first attempt
// only.
func (d *DiscoveryService) Announce(ctx context.Context, rendezvous string) error {
	routingDiscovery := routing.NewRoutingDiscovery(d.DHT)
	advertisedKey := addrSetKey(d.Host.Addrs())
	ttl, err := d.advertise(ctx, routingDiscovery, rendezvous)
	go d.readvertiseLoop(ctx, routingDiscovery, rendezvous, ttl, err)
	go d.readvertiseOnAddrChange(ctx, routingDiscovery, rendezvous, advertisedKey)
	return err
}

func (d *DiscoveryService) advertise(ctx context.Context, rd *routing.RoutingDiscovery, rendezvous string) (time.Duration, error) {
	// Serialise provides: the periodic loop and the address-change watcher may
	// fire close together, and a provider update should not race another one.
	d.advertiseMu.Lock()
	defer d.advertiseMu.Unlock()

	ttl, err := rd.Advertise(ctx, rendezvous)
	if err != nil {
		log.Printf("Warning: Failed to advertise on DHT for %q: %v", rendezvous, err)
		return 0, err
	}
	log.Printf("Announcing presence on DHT rendezvous: %q", rendezvous)
	return ttl, nil
}

// readvertiseOnAddrChange re-publishes the rendezvous record whenever the
// host's advertised addresses change. This covers the NAT-traversal events that
// happen after the initial provide: AutoRelay adding /p2p-circuit addresses
// once relay reservations succeed, and a direct public address appearing via
// automatic port mapping or AutoNAT. Without it, a NAT'd node's provider record
// would stay stuck on private addresses that remote entries cannot dial.
func (d *DiscoveryService) readvertiseOnAddrChange(ctx context.Context, rd *routing.RoutingDiscovery, rendezvous, advertisedKey string) {
	sub, err := d.Host.EventBus().Subscribe(new(event.EvtLocalAddressesUpdated))
	if err != nil {
		log.Printf("Warning: failed to watch address changes for %q: %v", rendezvous, err)
		return
	}
	defer sub.Close()

	lastKey := advertisedKey
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-sub.Out():
			if !ok {
				return
			}
			if _, ok := msg.(event.EvtLocalAddressesUpdated); !ok {
				continue
			}
			// The address manager updates host.Addrs() before emitting this
			// event, so reading it here sees the new address set.
			key := addrSetKey(d.Host.Addrs())
			if key == "" || key == lastKey {
				continue
			}
			ttl, err := d.advertise(ctx, rd, rendezvous)
			if err != nil {
				// Leave lastKey unchanged so a later address change retries.
				continue
			}
			lastKey = key
			log.Printf("Re-announced %q after address change (%d address(es), ttl %s)", rendezvous, strings.Count(key, "\n")+1, ttl.Round(time.Second))
		}
	}
}

// addrSetKey returns an order-independent key for addrs, used to detect changes
// in the host's advertised address set.
func addrSetKey(addrs []multiaddr.Multiaddr) string {
	if len(addrs) == 0 {
		return ""
	}
	keys := make([]string, len(addrs))
	for i, a := range addrs {
		keys[i] = a.String()
	}
	sort.Strings(keys)
	return strings.Join(keys, "\n")
}

func (d *DiscoveryService) readvertiseLoop(ctx context.Context, rd *routing.RoutingDiscovery, rendezvous string, ttl time.Duration, lastErr error) {
	for {
		wait := config.AnnounceRetryInterval
		if lastErr == nil && ttl > 0 {
			wait = ttl * 7 / 8
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		ttl, lastErr = d.advertise(ctx, rd, rendezvous)
	}
}

// FindPeers discovers other nodes announcing a specific rendezvous string.
// Results are cached in-memory with a 45s TTL to prevent DHT query saturation
// on bursty connection requests (e.g. web browser page loads). For relays an
// empty result is cached too, because every dial waits for that lookup.
// Concurrent cache misses are coalesced into a single Kad-DHT lookup via singleflight.
func (d *DiscoveryService) FindPeers(ctx context.Context, rendezvous string) ([]peer.AddrInfo, error) {
	// Check cache first
	d.cacheMutex.RLock()
	entry, found := d.peerCache[rendezvous]
	if found && time.Since(entry.timestamp) < peerCacheTTL {
		cached := make([]peer.AddrInfo, len(entry.peers))
		copy(cached, entry.peers)
		d.cacheMutex.RUnlock()
		return cached, nil
	}
	d.cacheMutex.RUnlock()

	// Singleflight coalesces all concurrent cache misses for the same rendezvous key into a single DHT query.
	// The shared query runs under the service context (not the first caller's), so one
	// cancelled SOCKS5 request cannot abort or truncate the lookup for every waiter.
	resCh := d.requestGroup.DoChan(rendezvous, func() (any, error) {
		// Double-check cache inside singleflight in case a concurrent caller just populated it.
		// The cached slice is shared rather than copied here: InvalidatePeer replaces
		// slices instead of mutating them in place, and every caller copies the result
		// returned by the singleflight below, so this saves a redundant copy.
		d.cacheMutex.RLock()
		if entry, found := d.peerCache[rendezvous]; found && time.Since(entry.timestamp) < peerCacheTTL {
			d.cacheMutex.RUnlock()
			return entry.peers, nil
		}
		d.cacheMutex.RUnlock()

		lookupCtx, cancel := context.WithTimeout(d.lifetime(), config.PeerLookupTimeout)
		defer cancel()

		// Checked before the lookup as well as after: a node that joins meanwhile did not search the network.
		joined := d.DHT.RoutingTable().Size() > 0

		routingDiscovery := routing.NewRoutingDiscovery(d.DHT)
		peerChan, err := routingDiscovery.FindPeers(lookupCtx, rendezvous)
		if err != nil {
			return nil, err
		}

		var peers []peer.AddrInfo
		for p := range peerChan {
			// Skip self and peers with no known addresses (they cannot be dialled).
			if p.ID == d.Host.ID() || len(p.Addrs) == 0 {
				continue
			}
			peers = append(peers, p)
		}

		// The DHT reports no lookup errors: an empty routing table also just yields no
		// peers. A lookup that ran out of time counts as complete, or every dial would
		// wait config.PeerLookupTimeout again while no relay is online.
		if len(peers) > 0 || (joined && d.DHT.RoutingTable().Size() > 0 && d.lifetime().Err() == nil) {
			d.SetPeers(rendezvous, peers)
		}

		return peers, nil
	})

	var res singleflight.Result
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res = <-resCh:
	}
	if res.Err != nil {
		return nil, res.Err
	}

	peers, ok := res.Val.([]peer.AddrInfo)
	if !ok {
		return nil, fmt.Errorf("unexpected peer result type from singleflight")
	}

	// Return a copy so caller mutations cannot corrupt other concurrent callers' views
	result := make([]peer.AddrInfo, len(peers))
	copy(result, peers)
	return result, nil
}

// SetPeers caches peers as the result of a completed lookup of rendezvous. An
// empty result is kept only for relays; exits must keep being looked up.
func (d *DiscoveryService) SetPeers(rendezvous string, peers []peer.AddrInfo) {
	if len(peers) == 0 && rendezvous != config.RendezvousRelay {
		return
	}
	d.cacheMutex.Lock()
	defer d.cacheMutex.Unlock()

	now := time.Now()
	if d.peerCache == nil {
		d.peerCache = make(map[string]peerCacheEntry)
	}
	d.peerCache[rendezvous] = peerCacheEntry{peers: slices.Clone(peers), timestamp: now}
	if len(peers) > 0 {
		if d.lastSeen == nil {
			d.lastSeen = make(map[string]time.Time)
		}
		d.lastSeen[rendezvous] = now
	}
}

// SeenRecently reports whether a lookup of rendezvous found at least one peer
// within seenWindow, even if every such peer has been evicted since.
func (d *DiscoveryService) SeenRecently(rendezvous string) bool {
	d.cacheMutex.RLock()
	defer d.cacheMutex.RUnlock()
	return time.Since(d.lastSeen[rendezvous]) < seenWindow
}

// lifetime returns the context that bounds background DHT work for this service.
func (d *DiscoveryService) lifetime() context.Context {
	if d.ctx != nil {
		return d.ctx
	}
	return context.Background()
}

// InvalidatePeer removes a failed peer from the in-memory cache so subsequent dials
// do not repeatedly attempt to route through a dead or unreachable node.
// Evicting the last peer drops the entry, so the next FindPeers looks up again.
func (d *DiscoveryService) InvalidatePeer(rendezvous string, id peer.ID) {
	d.cacheMutex.Lock()
	defer d.cacheMutex.Unlock()

	entry := d.peerCache[rendezvous]
	if len(entry.peers) == 0 {
		return
	}

	filtered := make([]peer.AddrInfo, 0, len(entry.peers))
	for _, p := range entry.peers {
		if p.ID != id {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		delete(d.peerCache, rendezvous)
		return
	}
	entry.peers = filtered
	d.peerCache[rendezvous] = entry
}
