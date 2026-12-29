package socks5

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// startProxy runs a Server on an OS-assigned port with a dialer that records the
// requested address and connects to it directly over loopback.
func startProxy(t *testing.T) (addr string, dialed <-chan string) {
	t.Helper()
	ch := make(chan string, 8)
	dialer := func(ctx context.Context, network, a string) (net.Conn, error) {
		ch <- a
		var d net.Dialer
		return d.DialContext(ctx, network, a)
	}
	return startProxyWith(t, dialer), ch
}

// startProxyWith runs a Server on an OS-assigned port with the given dialer.
func startProxyWith(t *testing.T, dialer DialerFunc) string {
	t.Helper()
	srv, err := NewServer(0, dialer)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe(ctx) }()
	<-srv.Ready()
	t.Cleanup(func() {
		cancel()
		if err := <-errCh; err != nil {
			t.Errorf("ListenAndServe: %v", err)
		}
	})
	return srv.Addr().String()
}

// TestHTTPProxy_AbsoluteURI verifies plain HTTP requests are forwarded through the dialer.
func TestHTTPProxy_AbsoluteURI(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Connection") != "" {
			t.Errorf("hop-by-hop header leaked to origin")
		}
		fmt.Fprint(w, "hello via circuit")
	}))
	defer origin.Close()

	proxyAddr, dialed := startProxy(t)
	proxyURL, _ := url.Parse("http://" + proxyAddr)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}

	resp, err := client.Get(origin.URL + "/page")
	if err != nil {
		t.Fatalf("GET through proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello via circuit" {
		t.Errorf("body = %q", body)
	}
	if got := <-dialed; got != strings.TrimPrefix(origin.URL, "http://") {
		t.Errorf("dialer got %q, want origin address", got)
	}
}

// TestHTTPProxy_Connect verifies CONNECT tunnels pass the hostname to the dialer
// unresolved and then relay raw bytes in both directions.
func TestHTTPProxy_Connect(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer echo.Close()
	go func() {
		c, err := echo.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(c, c)
	}()

	proxyAddr, dialed := startProxy(t)
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()

	target := echo.Addr().String()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT status = %d", resp.StatusCode)
	}
	if got := <-dialed; got != target {
		t.Errorf("dialer got %q, want %q", got, target)
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(br, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != "ping" {
		t.Errorf("echo = %q", buf)
	}
}

// TestHTTPProxy_ConnectHostnameNotResolved verifies CONNECT hostnames reach the dialer as-is.
func TestHTTPProxy_ConnectHostnameNotResolved(t *testing.T) {
	proxyAddr, dialed := startProxy(t)
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()

	host := "unresolvable.shadowlink.invalid:443"
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
	if got := <-dialed; got != host {
		t.Errorf("dialer got %q, want %q", got, host)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status = %d, want 502 for an unreachable target", resp.StatusCode)
	}
}

// TestDispatch_RejectsUnknownProtocol verifies non-SOCKS5, non-HTTP clients are dropped.
func TestDispatch_RejectsUnknownProtocol(t *testing.T) {
	proxyAddr, _ := startProxy(t)
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte{0x04, 0x01}); err != nil { // SOCKS4 greeting
		t.Fatalf("write: %v", err)
	}
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Error("expected the connection to be closed for an unsupported protocol")
	}
}

// TestHTTPProxy_ConnectReplyAfterHalfClose verifies a CONNECT client that has
// finished sending still gets the whole reply.
func TestHTTPProxy_ConnectReplyAfterHalfClose(t *testing.T) {
	target := serveOnce(t, replyAfterEOF)
	proxyAddr, _ := startProxy(t)
	conn := dialLoopback(t, proxyAddr)

	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT status = %d", resp.StatusCode)
	}
	checkReplyAfterHalfClose(t, conn, br)
}
