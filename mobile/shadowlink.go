package mobile

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/shadowlink/core/internal/config"
	"github.com/shadowlink/core/internal/discovery"
	"github.com/shadowlink/core/internal/network"
	"github.com/shadowlink/core/internal/socks5"
	"github.com/shadowlink/core/internal/telemetry"
	"github.com/shadowlink/core/internal/vpn"
)

// MobileNode represents a running ShadowLink entry node on iOS or Android.
// gomobile exports this struct and its methods to Swift and Kotlin automatically.
type MobileNode struct {
	ds      *discovery.DiscoveryService
	cancel  context.CancelFunc
	proxy   *socks5.Server
	done    chan struct{}
	stats   *telemetry.Stats
	started time.Time
	dial    telemetry.DialFunc

	vpnMu sync.Mutex
	vpn   *vpn.Engine
}

// StartEntryNode starts a ShadowLink entry node and a local SOCKS5 proxy on
// the given port. It is the entry point called by the Flutter MethodChannel when
// the user taps "Connect".
//
// socksPort is int64 because gomobile maps Go int64 → Java long / Swift Int.
// Use DefaultSOCKSPort() to get the standard value without hardcoding.
//
// Passing socksPort=0 lets the OS assign a free port (useful for testing).
func StartEntryNode(socksPort int64) (*MobileNode, error) {
	if socksPort < 0 || socksPort > 65535 {
		return nil, fmt.Errorf("mobile: socksPort %d out of range [0, 65535]", socksPort)
	}

	ctx, cancel := context.WithCancel(context.Background())

	// Port 0 lets the mobile OS assign a free P2P port.
	// Uses DefaultBootstrapPeers with bounded timeout to find DHT relay/exit nodes.
	ds, err := discovery.NewDiscoveryService(ctx, 0, config.DefaultBootstrapPeers)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("mobile: discovery service init failed: %w", err)
	}

	stats := &telemetry.Stats{}
	dialer := stats.WrapDialer(func(dialCtx context.Context, _, addr string) (net.Conn, error) {
		return network.DialCircuit(dialCtx, ds, addr, stats.SetNoRelay)
	})

	proxy, err := socks5.NewServer(int(socksPort), socks5.DialerFunc(dialer))
	if err != nil {
		cancel()
		_ = ds.Host.Close()
		return nil, fmt.Errorf("mobile: SOCKS5 proxy init failed: %w", err)
	}

	done := make(chan struct{})
	startErrCh := make(chan error, 1)
	go func() {
		defer close(done)
		// ListenAndServe returns nil on clean shutdown (ctx cancelled).
		if err := proxy.ListenAndServe(ctx); err != nil {
			select {
			case startErrCh <- err:
			default:
			}
			// Unexpected error — log it. On mobile we cannot os.Exit.
			fmt.Printf("mobile: SOCKS5 proxy exited with error: %v\n", err)
		}
	}()

	select {
	case err := <-startErrCh:
		cancel()
		_ = ds.Host.Close()
		return nil, fmt.Errorf("mobile: SOCKS5 proxy failed to start: %w", err)
	case <-proxy.Ready():
	}

	return &MobileNode{ds: ds, cancel: cancel, proxy: proxy, done: done, stats: stats, started: time.Now(), dial: dialer}, nil
}

// DefaultSOCKSPort returns the standard SOCKS5 proxy port for this build.
// Exposed via gomobile so host apps can read it without hardcoding the value.
func DefaultSOCKSPort() int64 {
	return int64(config.DefaultSOCKSPort)
}

// SOCKSPort returns the actual port the local SOCKS5 proxy is listening on.
// Especially useful when StartEntryNode was called with socksPort=0.
func (m *MobileNode) SOCKSPort() int64 {
	if m.proxy != nil {
		return int64(m.proxy.Port())
	}
	return 0
}

// Stop cleanly shuts down the ShadowLink entry node:
// it cancels all in-flight circuit dials, waits for the SOCKS5 proxy to terminate,
// and closes the libp2p host, freeing the P2P port binding immediately.
func (m *MobileNode) Stop() {
	m.StopVPN()
	m.cancel()
	if m.done != nil {
		<-m.done
	}
	if m.ds != nil && m.ds.Host != nil {
		_ = m.ds.Host.Close()
	}
}

// StatsJSON returns the node's live counters as a JSON object (the same shape
// the desktop daemon prints in --gui mode): peer ID, connected peers, bytes
// carried, circuits built and failed, and the last circuit error.
func (m *MobileNode) StatsJSON() string {
	if m == nil || m.stats == nil {
		return "{}"
	}
	snap := m.stats.NodeSnapshot(m.ds.Host, "ready", int(m.SOCKSPort()), m.started)
	snap.VPN = m.IsVPNActive()
	return telemetry.MarshalLine(snap)
}

// StartVPN routes a whole device through ShadowLink. fd is the TUN file
// descriptor from Android's VpnService.Builder.establish() (detached with
// ParcelFileDescriptor.detachFd, so the engine owns it and closes it on
// StopVPN). mtu must match the value given to VpnService.Builder.setMtu.
//
// TCP flows are carried over circuits, DNS queries are resolved through the
// exit node, and other UDP is dropped. The VPN must exclude this app itself
// (addDisallowedApplication) so the engine's own peer-to-peer connections do
// not loop back into the tunnel.
func (m *MobileNode) StartVPN(fd int64, mtu int64) error {
	if mtu < 576 || mtu > 65535 {
		return fmt.Errorf("mobile: mtu %d out of range [576, 65535]", mtu)
	}
	m.vpnMu.Lock()
	defer m.vpnMu.Unlock()
	if m.vpn != nil {
		return fmt.Errorf("mobile: VPN already running")
	}
	e, err := vpn.StartFD(int(fd), uint32(mtu), vpn.Dialer(m.dial), vpn.DefaultDNSUpstream)
	if err != nil {
		return err
	}
	m.vpn = e
	return nil
}

// StopVPN detaches the TUN device. The node keeps running as a local proxy.
func (m *MobileNode) StopVPN() {
	m.vpnMu.Lock()
	e := m.vpn
	m.vpn = nil
	m.vpnMu.Unlock()
	if e != nil {
		e.Stop()
	}
}

// IsVPNActive reports whether a TUN device is attached.
func (m *MobileNode) IsVPNActive() bool {
	m.vpnMu.Lock()
	defer m.vpnMu.Unlock()
	return m.vpn != nil
}
