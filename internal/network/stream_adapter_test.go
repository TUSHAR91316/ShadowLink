package network

import (
	"net"
	"testing"
)

// TestStreamAdapterLocalAddrIsValidTCPAddr guards against returning a stub
// *net.TCPAddr with a nil IP. SOCKS5 servers encode the outgoing connection's
// local address in their success reply and close the client connection when
// that address cannot be formatted.
func TestStreamAdapterLocalAddrIsValidTCPAddr(t *testing.T) {
	var a streamAdapter

	local, ok := a.LocalAddr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("LocalAddr() = %T, want *net.TCPAddr", a.LocalAddr())
	}
	if local.IP == nil || local.IP.To4() == nil {
		t.Fatalf("LocalAddr() IP = %v, want non-nil IPv4-formattable IP", local.IP)
	}

	remote, ok := a.RemoteAddr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("RemoteAddr() = %T, want *net.TCPAddr", a.RemoteAddr())
	}
	if remote.IP == nil || remote.IP.To4() == nil {
		t.Fatalf("RemoteAddr() IP = %v, want non-nil IPv4-formattable IP", remote.IP)
	}
}
