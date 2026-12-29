package socks5

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestNewServer_NilDialer verifies that a nil dialer is replaced with the
// safe TCP fallback so the server is still usable for testing.
func TestNewServer_NilDialer(t *testing.T) {
	srv, err := NewServer(0, nil)
	if err != nil {
		t.Fatalf("NewServer with nil dialer: %v", err)
	}
	if srv == nil {
		t.Fatal("NewServer returned nil server")
	}
}

// TestNewServer_CustomDialer verifies a custom dialer is accepted without error.
func TestNewServer_CustomDialer(t *testing.T) {
	dialer := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return net.Dial(network, addr)
	}
	srv, err := NewServer(0, dialer)
	if err != nil {
		t.Fatalf("NewServer with custom dialer: %v", err)
	}
	if srv == nil {
		t.Fatal("NewServer returned nil")
	}
}

// TestListenAndServe_ContextCancellation verifies that cancelling the context
// causes ListenAndServe to return nil (clean shutdown, not a panic/Fatalf).
func TestListenAndServe_ContextCancellation(t *testing.T) {
	// Use port 0 so the OS assigns a free port (avoids test port conflicts).
	srv, err := NewServer(0, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(ctx)
	}()

	// Give the server a moment to start listening
	time.Sleep(50 * time.Millisecond)

	// Cancel the context → must trigger clean shutdown
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("ListenAndServe must return nil on clean shutdown, got: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("ListenAndServe did not shut down within 3 seconds after context cancellation")
	}
}

// TestListenAndServe_PortInUse verifies that starting a server on an already-
// occupied port returns an error immediately.
func TestListenAndServe_PortInUse(t *testing.T) {
	// Bind a port to occupy it
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to bind test port: %v", err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port

	srv, _ := NewServer(port, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err = srv.ListenAndServe(ctx)
	if err == nil {
		t.Error("ListenAndServe must fail when the port is already in use")
	}
}

// TestServer_AddrAndPortInspection verifies that Addr() and Port() correctly reflect
// the dynamically allocated ephemeral port when port 0 is configured.
func TestServer_AddrAndPortInspection(t *testing.T) {
	srv, err := NewServer(0, nil)
	if err != nil {
		t.Fatalf("NewServer(0): %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(ctx)
	}()

	// Wait until server has bound to port
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if srv.Port() > 0 && srv.Addr() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if srv.Port() <= 0 {
		t.Errorf("expected dynamically bound port > 0, got %d", srv.Port())
	}
	if srv.Addr() == nil {
		t.Error("expected non-nil Addr()")
	}

	cancel()
	<-errCh
}

// TestServer_NoLocalDNSResolution verifies that hostname requests reach the dialer
// unresolved, so DNS lookups happen at the exit node instead of leaking locally.
func TestServer_NoLocalDNSResolution(t *testing.T) {
	gotAddr := make(chan string, 1)
	dialer := func(ctx context.Context, network, addr string) (net.Conn, error) {
		gotAddr <- addr
		c1, c2 := net.Pipe()
		go c2.Close()
		return &tcpAddrConn{c1}, nil
	}
	srv, err := NewServer(0, dialer)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.ListenAndServe(ctx) //nolint:errcheck
	<-srv.Ready()

	conn, err := net.Dial("tcp", srv.Addr().String())
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()

	host := "unresolvable.shadowlink.invalid"
	req := []byte{5, 1, 0} // greeting: version 5, one method, no-auth
	req = append(req, 5, 1, 0, 3, byte(len(host)))
	req = append(req, host...)
	req = append(req, 0x01, 0xBB) // port 443
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("write request: %v", err)
	}

	select {
	case addr := <-gotAddr:
		if addr != host+":443" {
			t.Errorf("dialer got %q, want %q (hostname must not be resolved locally)", addr, host+":443")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("dialer was never called — hostname was likely resolved locally and failed")
	}
}

// tcpAddrConn reports TCP addresses, which go-socks5 requires for its reply.
type tcpAddrConn struct{ net.Conn }

func (c *tcpAddrConn) LocalAddr() net.Addr  { return &net.TCPAddr{} }
func (c *tcpAddrConn) RemoteAddr() net.Addr { return &net.TCPAddr{} }

// serveOnce accepts one loopback connection, hands it to handle and closes it.
func serveOnce(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		handle(c)
	}()
	return ln.Addr().String()
}

// dialLoopback connects to addr with a deadline, so a missing EOF fails the test.
func dialLoopback(t *testing.T, addr string) *net.TCPConn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn.(*net.TCPConn)
}

// socksConnect asks the proxy for host:port and returns the connection and the
// reply code.
func socksConnect(t *testing.T, proxyAddr, host string, port int) (*net.TCPConn, byte) {
	t.Helper()
	conn := dialLoopback(t, proxyAddr)
	req := []byte{5, 1, 0, 5, 1, 0, 3, byte(len(host))}
	req = append(req, host...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("write request: %v", err)
	}
	var reply [12]byte // method choice (2) + IPv4 reply (10)
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("read reply: %v", err)
	}
	return conn, reply[3]
}

// socksOpen is socksConnect for a loopback target that must be reachable.
func socksOpen(t *testing.T, proxyAddr, target string) *net.TCPConn {
	t.Helper()
	addr, err := net.ResolveTCPAddr("tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	conn, code := socksConnect(t, proxyAddr, addr.IP.String(), addr.Port)
	if code != 0 {
		t.Fatalf("SOCKS reply code = %d", code)
	}
	return conn
}

var longReply = bytes.Repeat([]byte("reply"), 50000)

// replyAfterEOF answers only once the client has finished sending.
func replyAfterEOF(c net.Conn) {
	if req, err := io.ReadAll(c); err == nil && string(req) == "request" {
		_, _ = c.Write(longReply)
	}
}

func checkReplyAfterHalfClose(t *testing.T, conn *net.TCPConn, r io.Reader) {
	t.Helper()
	if _, err := conn.Write([]byte("request")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatalf("CloseWrite: %v", err)
	}
	if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, longReply) {
		t.Fatalf("read %d bytes, %v; want %d", len(got), err, len(longReply))
	}
}

// TestSOCKS5_ServerCloses verifies the client sees EOF when the server closes.
func TestSOCKS5_ServerCloses(t *testing.T) {
	target := serveOnce(t, func(c net.Conn) { _, _ = c.Write([]byte("body")) })
	proxyAddr, _ := startProxy(t)
	conn := socksOpen(t, proxyAddr, target)
	if got, err := io.ReadAll(conn); err != nil || string(got) != "body" {
		t.Fatalf("read %q, %v", got, err)
	}
}

// TestSOCKS5_ReplyAfterHalfClose verifies a client that has finished sending
// still gets the whole reply.
func TestSOCKS5_ReplyAfterHalfClose(t *testing.T) {
	target := serveOnce(t, replyAfterEOF)
	proxyAddr, _ := startProxy(t)
	conn := socksOpen(t, proxyAddr, target)
	checkReplyAfterHalfClose(t, conn, conn)
}

// circuitSpy reports when it is closed. Its read deadlines expire at once, so
// tests need not wait for halfClosedIdle.
type circuitSpy struct {
	*net.TCPConn
	onClose func()
}

func (c circuitSpy) SetReadDeadline(time.Time) error {
	return c.TCPConn.SetReadDeadline(time.Unix(1, 0))
}

func (c circuitSpy) Close() error {
	c.onClose()
	return c.TCPConn.Close()
}

// TestSOCKS5_ClientCloses verifies that when the client leaves, the server sees
// EOF and the circuit is closed even if the server never closes its side.
func TestSOCKS5_ClientCloses(t *testing.T) {
	for name, halfClose := range map[string]bool{"circuit can half-close": true, "circuit cannot half-close": false} {
		t.Run(name, func(t *testing.T) {
			sawEOF := make(chan error, 1)
			release := make(chan struct{})
			defer close(release)
			target := serveOnce(t, func(c net.Conn) {
				_, err := io.ReadAll(c)
				sawEOF <- err
				<-release // stay silent and open
			})

			closed := make(chan struct{})
			proxyAddr := startProxyWith(t, func(ctx context.Context, network, addr string) (net.Conn, error) {
				var d net.Dialer
				c, err := d.DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				spy := circuitSpy{c.(*net.TCPConn), sync.OnceFunc(func() { close(closed) })}
				if halfClose {
					return spy, nil
				}
				return struct{ net.Conn }{spy}, nil
			})
			_ = socksOpen(t, proxyAddr, target).Close()

			timeout := time.After(5 * time.Second)
			select {
			case err := <-sawEOF:
				if err != nil {
					t.Errorf("server read: %v", err)
				}
			case <-timeout:
				t.Fatal("server never saw EOF")
			}
			select {
			case <-closed:
			case <-timeout:
				t.Fatal("circuit stayed open after the client left")
			}
		})
	}
}

// TestSOCKS5_FailedDialNotLogged verifies the destination of a failed
// connection is not printed.
func TestSOCKS5_FailedDialNotLogged(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stdout := os.Stdout
	os.Stdout = w // go-socks5 picks its default log target when the server is made
	proxyAddr := startProxyWith(t, func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no circuit")
	})
	os.Stdout = stdout

	const host = "secret.shadowlink.invalid"
	conn, code := socksConnect(t, proxyAddr, host, 443)
	if code == 0 {
		t.Error("SOCKS reply reported success for a failed dial")
	}
	// The library logs before it closes the connection.
	if _, err := io.ReadAll(conn); err != nil {
		t.Fatalf("read to EOF: %v", err)
	}
	_ = w.Close()
	if out, _ := io.ReadAll(r); strings.Contains(string(out), host) {
		t.Errorf("destination was logged: %q", out)
	}
}
