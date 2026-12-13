// Package vpn turns a TUN device into ShadowLink circuits, so every app on a
// device is routed without per-app proxy settings (Android VpnService mode).
//
// A userspace TCP/IP stack (gVisor, via tun2socks' core) terminates each flow
// that the OS writes into the TUN device:
//
//   - TCP flows are dialled through the circuit dialer to the original
//     destination address, then piped in both directions.
//   - UDP port 53 (DNS) is answered by forwarding each query over DNS-over-TCP
//     through a circuit to a public resolver, so lookups happen at the exit and
//     never reach the local network's resolver.
//   - All other UDP (for example QUIC) is dropped. Circuits carry TCP only, so
//     dropping is what keeps that traffic from leaking around the tunnel; apps
//     fall back to TCP.
package vpn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/adapter"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// Dialer opens a TCP connection to addr through a ShadowLink circuit.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// DefaultDNSUpstream is the resolver queried through the exit node.
const DefaultDNSUpstream = "1.1.1.1:53"

const (
	tcpConnectTimeout = 35 * time.Second
	dnsQueryTimeout   = 12 * time.Second
	dnsIdleTimeout    = 30 * time.Second
	dnsMaxMessage     = 65535
)

var (
	vpnCopyPool = sync.Pool{
		New: func() any {
			b := make([]byte, 32*1024)
			return &b
		},
	}
	dnsBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, dnsMaxMessage)
			return &b
		},
	}
)

// Engine owns the userspace network stack attached to one TUN link endpoint.
type Engine struct {
	stack   *stack.Stack
	link    stack.LinkEndpoint
	closer  func()
	handler *handler
	once    sync.Once
}

// Start attaches a network stack to link and routes its flows through dial.
// closeLink, if non-nil, is called on Stop to release the underlying device.
// dnsUpstream is a "host:port" resolver reached through circuits ("" for default).
func Start(link stack.LinkEndpoint, closeLink func(), dial Dialer, dnsUpstream string) (*Engine, error) {
	if dial == nil {
		return nil, errors.New("vpn: nil dialer")
	}
	if dnsUpstream == "" {
		dnsUpstream = DefaultDNSUpstream
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &handler{
		ctx:    ctx,
		cancel: cancel,
		dial:   dial,
		dns:    newDNSClient(dial, dnsUpstream),
	}
	s, err := core.CreateStack(&core.Config{LinkEndpoint: link, TransportHandler: h})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("vpn: create network stack: %w", err)
	}
	return &Engine{stack: s, link: link, closer: closeLink, handler: h}, nil
}

// Stop tears down the stack, closes every flow and releases the device.
func (e *Engine) Stop() {
	e.once.Do(func() {
		e.handler.cancel()
		e.handler.dns.close()
		e.stack.Close()
		if e.closer != nil {
			e.closer()
		}
		e.stack.Wait()
	})
}

// handler implements adapter.TransportHandler.
type handler struct {
	ctx    context.Context
	cancel context.CancelFunc
	dial   Dialer
	dns    *dnsClient
}

var _ adapter.TransportHandler = (*handler)(nil)

func (h *handler) HandleTCP(c adapter.TCPConn) {
	go h.handleTCP(c, endpointAddr(c.ID().LocalAddress.String(), c.ID().LocalPort))
}

func (h *handler) handleTCP(c net.Conn, dst string) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(h.ctx, tcpConnectTimeout)
	up, err := h.dial(ctx, "tcp", dst)
	cancel()
	if err != nil {
		// Never log dst: it is the user's browsing destination.
		if h.ctx.Err() == nil {
			log.Printf("VPN: circuit for TCP flow failed: %v", err)
		}
		return
	}
	defer up.Close()

	stop := context.AfterFunc(h.ctx, func() {
		_ = c.Close()
		_ = up.Close()
	})
	defer stop()
	pipe(c, up)
}

func (h *handler) HandleUDP(c adapter.UDPConn) {
	if c.ID().LocalPort != 53 {
		// Circuits carry TCP only; dropping keeps UDP from bypassing the tunnel.
		_ = c.Close()
		return
	}
	go h.serveDNS(c)
}

// serveDNS answers DNS queries arriving on one UDP flow until it goes idle.
func (h *handler) serveDNS(c net.Conn) {
	defer c.Close()
	stop := context.AfterFunc(h.ctx, func() { _ = c.Close() })
	defer stop()

	bufPtr := dnsBufPool.Get().(*[]byte)
	defer dnsBufPool.Put(bufPtr)
	buf := *bufPtr
	for {
		_ = c.SetReadDeadline(time.Now().Add(dnsIdleTimeout))
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		query := append([]byte(nil), buf[:n]...)
		go func() {
			resp, err := h.dns.exchange(h.ctx, query)
			if err != nil {
				if h.ctx.Err() == nil {
					log.Printf("VPN: DNS over circuit failed: %v", err)
				}
				return // the app's resolver retries or times out
			}
			_, _ = c.Write(resp)
		}()
	}
}

func endpointAddr(ip string, port uint16) string {
	return net.JoinHostPort(ip, strconv.Itoa(int(port)))
}

// pipe copies both ways using pooled buffers and returns once either side is finished.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		bufPtr := vpnCopyPool.Get().(*[]byte)
		_, _ = io.CopyBuffer(dst, src, *bufPtr)
		vpnCopyPool.Put(bufPtr)
		// Half-close so the peer sees EOF while the other direction drains.
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	// Give the other direction a moment to flush, then force both closed.
	t := time.NewTimer(5 * time.Second)
	select {
	case <-done:
	case <-t.C:
	}
	t.Stop()
	_ = a.Close()
	_ = b.Close()
}
