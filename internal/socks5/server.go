package socks5

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	socks5lib "github.com/armon/go-socks5"

	"github.com/shadowlink/core/internal/pipe"
)

// Server is the local entry proxy that accepts browser/app connections over
// SOCKS5 or HTTP (CONNECT and absolute-URI requests) on a single port, and dials
// out through the ShadowLink onion circuit.
type Server struct {
	port      int
	srv       *socks5lib.Server
	dial      DialerFunc
	addr      net.Addr
	mu        sync.RWMutex
	ready     chan struct{}
	readyOnce sync.Once
}

// Addr returns the network address the server is listening on, or nil if not yet active.
func (s *Server) Addr() net.Addr {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// Port returns the actual TCP port the server is listening on, or the configured port if not yet active.
func (s *Server) Port() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.addr != nil {
		if tcpAddr, ok := s.addr.(*net.TCPAddr); ok {
			return tcpAddr.Port
		}
	}
	return s.port
}

// Ready returns a channel that is closed as soon as the server has bound to its listening port.
func (s *Server) Ready() <-chan struct{} {
	return s.ready
}

// DialerFunc is the function signature used to create outbound connections.
// For ShadowLink, the dialer builds an onion circuit via libp2p instead of
// dialing TCP directly.
type DialerFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// remoteResolver defers name resolution to the far end of the circuit.
//
// go-socks5's default resolver looks up every requested hostname with the local
// system DNS before dialing, which leaks the user's browsing destinations to
// their ISP/LAN resolver. Returning a nil IP makes the library hand the dialer
// the original "host:port", so the exit node performs the lookup instead.
type remoteResolver struct{}

func (remoteResolver) Resolve(ctx context.Context, _ string) (context.Context, net.IP, error) {
	return ctx, nil, nil
}

// socksUpstream is the circuit side of a SOCKS5 connection. go-socks5 copies the
// data itself and has no idle limit, so this applies pipe.HalfClosedIdle: a client
// that left would otherwise keep the circuit open for as long as the server does.
type socksUpstream struct {
	net.Conn
	halfClosed atomic.Bool
}

func (c *socksUpstream) Read(p []byte) (int, error) {
	if c.halfClosed.Load() {
		_ = c.SetReadDeadline(time.Now().Add(pipe.HalfClosedIdle))
	}
	return c.Conn.Read(p)
}

// CloseWrite is called by go-socks5, which ignores the error, once the client
// has finished sending.
func (c *socksUpstream) CloseWrite() error {
	c.halfClosed.Store(true)
	_ = c.SetReadDeadline(time.Now().Add(pipe.HalfClosedIdle)) // also covers a Read already waiting
	if err := pipe.CloseWrite(c.Conn); err != nil {
		return c.Close()
	}
	return nil
}

// NewServer creates a SOCKS5 proxy server that uses dialer for all outbound
// connections. If dialer is nil, a safe direct-TCP fallback is used (useful for
// local testing without a live dVPN network).
func NewServer(port int, dialer DialerFunc) (*Server, error) {
	if dialer == nil {
		dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
			log.Printf("SOCKS5: no dVPN circuit available — dialing directly (destination omitted)")
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		}
	}

	server, err := socks5lib.New(&socks5lib.Config{
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &socksUpstream{Conn: conn}, nil
		},
		Resolver: remoteResolver{},
		// The library logs the site name when a connection fails.
		Logger: log.New(io.Discard, "", 0),
	})
	if err != nil {
		return nil, fmt.Errorf("socks5: failed to create server: %w", err)
	}

	return &Server{
		port:  port,
		srv:   server,
		dial:  dialer,
		ready: make(chan struct{}),
	}, nil
}

// ListenAndServe binds to the configured port and serves SOCKS5 connections
// until the ctx is cancelled. Returns nil on clean shutdown; returns the
// underlying network error on unexpected failure.
func (s *Server) ListenAndServe(ctx context.Context) error {
	// Binds strictly to 127.0.0.1 loopback interface to prevent unauthenticated
	// proxy access or network pivoting from the local LAN.
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("socks5: listen on %s: %w", addr, err)
	}

	s.mu.Lock()
	s.addr = listener.Addr()
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok {
		s.port = tcpAddr.Port
	}
	s.mu.Unlock()

	s.readyOnce.Do(func() {
		close(s.ready)
	})

	log.Printf("SOCKS5 proxy listening on %s", listener.Addr().String())

	// Watch for context cancellation in a dedicated goroutine and close the
	// listener when signalled. stopCh ensures the goroutine exits when the
	// server terminates normally (before ctx is cancelled).
	stopCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-stopCh:
		}
	}()

	// One port serves both SOCKS5 and HTTP proxy clients: the first byte of each
	// connection picks the protocol (0x05 for SOCKS5, an uppercase letter for HTTP).
	httpL := newChanListener(listener.Addr())
	hs := s.serveHTTP(ctx, httpL)

	var serveErr error
	for {
		conn, err := listener.Accept()
		if err != nil {
			serveErr = err
			break
		}
		go s.dispatch(conn, httpL)
	}
	close(stopCh)
	_ = httpL.Close()
	_ = hs.Close()

	// When the context is cancelled, listener.Close() makes Accept return a
	// "use of closed network connection" error. This is expected and clean;
	// mask it with nil so callers don't treat shutdown as a failure.
	if ctx.Err() != nil {
		return nil
	}

	// An unexpected listener error — surface it to the caller with context.
	if serveErr != nil && !isClosedErr(serveErr) {
		return fmt.Errorf("socks5: server error: %w", serveErr)
	}
	return nil
}
