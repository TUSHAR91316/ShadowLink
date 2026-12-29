// Package telemetry keeps privacy-safe, in-memory counters for a running node:
// bytes carried, circuits built or failed, and streams served for other peers.
// It never records destinations, peer IDs of circuit hops or timing per site.
package telemetry

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/libp2p/go-libp2p/core/host"

	"github.com/shadowlink/core/internal/pipe"
)

// DialFunc matches the SOCKS5 server's dialer signature.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Stats holds the live counters for one node. The zero value is ready to use.
type Stats struct {
	bytesUp        atomic.Uint64
	bytesDown      atomic.Uint64
	circuitsOK     atomic.Uint64
	circuitsFailed atomic.Uint64
	activeCircuits atomic.Int64
	served         atomic.Uint64
	activeServed   atomic.Int64
	direct         atomic.Bool
	noRelay        atomic.Bool
	proxySet       atomic.Bool

	mu        sync.Mutex
	lastError string
	lastErrAt time.Time
}

// Snapshot is the JSON shape reported to user interfaces.
type Snapshot struct {
	Phase          string   `json:"phase"`
	PeerID         string   `json:"peer_id,omitempty"`
	ListenAddrs    []string `json:"listen_addrs,omitempty"`
	Peers          int      `json:"peers"`
	SOCKSPort      int      `json:"socks_port,omitempty"`
	BytesUp        uint64   `json:"bytes_up"`
	BytesDown      uint64   `json:"bytes_down"`
	CircuitsOK     uint64   `json:"circuits_ok"`
	CircuitsFailed uint64   `json:"circuits_failed"`
	ActiveCircuits int64    `json:"active_circuits"`
	Served         uint64   `json:"served"`
	ActiveServed   int64    `json:"active_served"`
	LastError      string   `json:"last_error,omitempty"`
	LastErrorAge   int64    `json:"last_error_age_s,omitempty"`
	Uptime         int64    `json:"uptime_s"`
	VPN            bool     `json:"vpn,omitempty"` // a device-wide TUN is attached (mobile)
	// Direct is true while no other exit is online and this entry+exit node
	// sends its own traffic straight out instead of through circuits.
	Direct bool `json:"direct,omitempty"`
	// NoRelay is true while no relay is online and circuits go straight to the
	// exit, which then sees both this device's IP and the destination.
	NoRelay bool `json:"no_relay,omitempty"`
	// ProxySet is true once the OS system proxy really points at this node.
	ProxySet bool `json:"proxy_set,omitempty"`
}

// WrapDialer counts circuits and the bytes that flow over them.
func (s *Stats) WrapDialer(dial DialFunc) DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		if err != nil {
			// A cancelled request (the browser gave up) is not a network failure.
			if ctx.Err() == nil {
				s.circuitsFailed.Add(1)
				s.setError(err.Error())
			}
			return nil, err
		}
		s.circuitsOK.Add(1)
		s.activeCircuits.Add(1)
		return &countingConn{Conn: conn, stats: s}, nil
	}
}

// TrackServed records a stream this node relays or egresses for another peer.
// Call the returned function when the stream ends.
func (s *Stats) TrackServed() (done func()) {
	s.served.Add(1)
	s.activeServed.Add(1)
	var once sync.Once
	return func() { once.Do(func() { s.activeServed.Add(-1) }) }
}

// SetDirect records whether this node's own traffic is bypassing circuits.
func (s *Stats) SetDirect(v bool) { s.direct.Store(v) }

// SetNoRelay records whether circuits currently skip the relay hop.
func (s *Stats) SetNoRelay(v bool) { s.noRelay.Store(v) }

// SetProxySet records whether the OS system proxy points at this node.
func (s *Stats) SetProxySet(v bool) { s.proxySet.Store(v) }

func (s *Stats) setError(msg string) {
	s.mu.Lock()
	s.lastError = msg
	s.lastErrAt = time.Now()
	s.mu.Unlock()
}

// Snapshot returns the current counters. Identity fields are filled by the caller.
func (s *Stats) Snapshot() Snapshot {
	snap := Snapshot{
		BytesUp:        s.bytesUp.Load(),
		BytesDown:      s.bytesDown.Load(),
		CircuitsOK:     s.circuitsOK.Load(),
		CircuitsFailed: s.circuitsFailed.Load(),
		ActiveCircuits: s.activeCircuits.Load(),
		Served:         s.served.Load(),
		ActiveServed:   s.activeServed.Load(),
		Direct:         s.direct.Load(),
		NoRelay:        s.noRelay.Load(),
		ProxySet:       s.proxySet.Load(),
	}
	s.mu.Lock()
	if s.lastError != "" {
		snap.LastError = s.lastError
		snap.LastErrorAge = int64(time.Since(s.lastErrAt).Seconds())
	}
	s.mu.Unlock()
	return snap
}

// MarshalLine encodes snap as a single JSON line.
func MarshalLine(snap Snapshot) string {
	b, err := json.Marshal(snap)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// countingConn counts application bytes in each direction.
type countingConn struct {
	net.Conn
	stats  *Stats
	closed atomic.Bool
}

func (c *countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.stats.bytesDown.Add(uint64(n)) // #nosec G115 -- n is a non-negative byte count
	}
	return n, err
}

func (c *countingConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.stats.bytesUp.Add(uint64(n)) // #nosec G115 -- n is a non-negative byte count
	}
	return n, err
}

// CloseWrite passes a half-close through to the circuit, so the far end learns
// that this side has finished sending.
func (c *countingConn) CloseWrite() error { return pipe.CloseWrite(c.Conn) }

func (c *countingConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.stats.activeCircuits.Add(-1)
	}
	return c.Conn.Close()
}

// NodeSnapshot fills a snapshot with the node's identity and peer count from h.
// h may be nil while the node is still starting.
func (s *Stats) NodeSnapshot(h host.Host, phase string, socksPort int, started time.Time) Snapshot {
	snap := s.Snapshot()
	snap.Phase = phase
	snap.SOCKSPort = socksPort
	snap.Uptime = int64(time.Since(started).Seconds())
	if h != nil {
		snap.PeerID = h.ID().String()
		snap.Peers = len(h.Network().Peers())
		for _, a := range h.Addrs() {
			snap.ListenAddrs = append(snap.ListenAddrs, a.String())
		}
	}
	return snap
}
