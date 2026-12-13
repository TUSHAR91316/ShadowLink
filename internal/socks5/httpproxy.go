package socks5

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// proxyCopyPool reuses 32 KiB buffers across HTTP proxy responses and CONNECT
// tunnels so high-concurrency browser traffic avoids per-stream heap churn.
var proxyCopyPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32*1024)
		return &b
	},
}

// socks5Version is the first byte of every SOCKS5 client greeting.
const socks5Version = 0x05

// peekedConn replays bytes already buffered by protocol sniffing before reading
// from the underlying connection, so the real handler sees the full stream.
type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// chanListener is a net.Listener fed by the sniffing accept loop. It lets a
// standard http.Server serve only the connections identified as HTTP.
type chanListener struct {
	addr   net.Addr
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newChanListener(addr net.Addr) *chanListener {
	return &chanListener{addr: addr, conns: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) push(c net.Conn) {
	select {
	case l.conns <- c:
	case <-l.closed:
		_ = c.Close()
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

// hopHeaders are connection-scoped headers that a proxy must not forward.
var hopHeaders = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
	"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// httpProxy serves HTTP proxy requests (CONNECT tunnels and absolute-URI
// requests) through the circuit dialer. Hostnames are passed to the dialer
// unresolved, so DNS resolution happens at the exit node, just like SOCKS5.
//
// Many clients only speak HTTP proxying: the Windows system proxy setting is
// honoured by browsers as an HTTP proxy, and a "socks=" entry there makes
// Chromium and WinINet speak SOCKS4, which a SOCKS5-only server rejects.
type httpProxy struct {
	dial      DialerFunc
	transport *http.Transport
}

func newHTTPProxy(dial DialerFunc) *httpProxy {
	return &httpProxy{
		dial: dial,
		transport: &http.Transport{
			Proxy:                 nil, // never chain to another proxy
			DialContext:           dial,
			ForceAttemptHTTP2:     false,
			MaxIdleConns:          32,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
		},
	}
}

func (p *httpProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.serveConnect(w, r)
		return
	}
	if !r.URL.IsAbs() || r.URL.Host == "" {
		http.Error(w, "ShadowLink is a proxy: configure it as your HTTP proxy, then request absolute URLs.", http.StatusBadRequest)
		return
	}
	if r.URL.Scheme != "http" {
		http.Error(w, "unsupported proxy scheme "+r.URL.Scheme, http.StatusBadRequest)
		return
	}

	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range hopHeaders {
		out.Header.Del(h)
	}
	resp, err := p.transport.RoundTrip(out)
	if err != nil {
		log.Printf("HTTP proxy: request failed: %v", err)
		http.Error(w, "ShadowLink could not build a circuit to this site. Check that relay and exit peers are reachable.", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for _, h := range hopHeaders {
		resp.Header.Del(h)
	}
	for k, vv := range resp.Header {
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	bufPtr := proxyCopyPool.Get().(*[]byte)
	_, _ = io.CopyBuffer(w, resp.Body, *bufPtr)
	proxyCopyPool.Put(bufPtr)
}

func (p *httpProxy) serveConnect(w http.ResponseWriter, r *http.Request) {
	target := r.Host
	if _, _, err := net.SplitHostPort(target); err != nil {
		http.Error(w, "CONNECT target must be host:port", http.StatusBadRequest)
		return
	}

	upstream, err := p.dial(r.Context(), "tcp", target)
	if err != nil {
		log.Printf("HTTP proxy: CONNECT failed: %v", err)
		http.Error(w, "ShadowLink could not build a circuit to this site. Check that relay and exit peers are reachable.", http.StatusBadGateway)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		http.Error(w, "connection hijacking unsupported", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		_ = client.Close()
		_ = upstream.Close()
		return
	}

	// Forward any bytes the client pipelined after the CONNECT request.
	if n := buf.Reader.Buffered(); n > 0 {
		pending, _ := buf.Reader.Peek(n)
		if _, err := upstream.Write(pending); err != nil {
			_ = client.Close()
			_ = upstream.Close()
			return
		}
	}

	pipe(client, upstream)
}

// pipe copies data both ways using pooled buffers and closes both ends when either side finishes.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		bufPtr := proxyCopyPool.Get().(*[]byte)
		_, _ = io.CopyBuffer(dst, src, *bufPtr)
		proxyCopyPool.Put(bufPtr)
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}

// sniffTimeout bounds how long an idle client may hold a connection before
// sending its first byte.
const sniffTimeout = 10 * time.Second

// dispatch reads the first byte of conn and routes it to the SOCKS5 or HTTP handler.
func (s *Server) dispatch(conn net.Conn, httpL *chanListener) {
	_ = conn.SetReadDeadline(time.Now().Add(sniffTimeout))
	br := bufio.NewReader(conn)
	first, err := br.Peek(1)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return
	}
	pc := &peekedConn{Conn: conn, r: br}

	if first[0] == socks5Version {
		_ = s.srv.ServeConn(pc)
		return
	}
	if isHTTPMethodByte(first[0]) {
		httpL.push(pc)
		return
	}
	_ = conn.Close()
}

// isHTTPMethodByte reports whether b can start an HTTP request line (an
// uppercase token such as GET, POST or CONNECT).
func isHTTPMethodByte(b byte) bool {
	return b >= 'A' && b <= 'Z'
}

// isClosedErr reports whether err comes from a listener that was closed on purpose.
func isClosedErr(err error) bool {
	return errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "use of closed network connection")
}

// serveHTTP runs the HTTP proxy over the connections dispatch hands it.
func (s *Server) serveHTTP(ctx context.Context, l *chanListener) *http.Server {
	hs := &http.Server{
		Handler:           newHTTPProxy(s.dial),
		ReadHeaderTimeout: 15 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	go func() { _ = hs.Serve(l) }()
	return hs
}
