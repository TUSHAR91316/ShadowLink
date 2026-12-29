package pipe

import (
	"io"
	"net"
	"testing"
	"time"
)

// tcpPair returns the two ends of a loopback TCP connection.
func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	server, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client, server
}

// TestBoth_ReplyAfterHalfClose: a client that finishes sending must still get
// the whole answer.
func TestBoth_ReplyAfterHalfClose(t *testing.T) {
	client, left := tcpPair(t)
	right, server := tcpPair(t)
	done := make(chan error, 1)
	go func() { done <- Both(left, right) }()

	if _, err := client.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if err := CloseWrite(client); err != nil {
		t.Fatal(err)
	}
	if req, err := io.ReadAll(server); err != nil || string(req) != "request" {
		t.Fatalf("server read %q, %v", req, err)
	}
	if _, err := server.Write([]byte("reply")); err != nil {
		t.Fatal(err)
	}
	_ = server.Close()
	if reply, err := io.ReadAll(client); err != nil || string(reply) != "reply" {
		t.Fatalf("client read %q, %v", reply, err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Both = %v", err)
	}
}

// TestBoth_IdleAfterHalfClose: a silent server must not keep the pipe open
// after the client has gone.
func TestBoth_IdleAfterHalfClose(t *testing.T) {
	old := halfClosedIdle
	halfClosedIdle = 20 * time.Millisecond
	t.Cleanup(func() { halfClosedIdle = old })

	client, left := tcpPair(t)
	right, _ := tcpPair(t)
	done := make(chan error, 1)
	go func() { done <- Both(left, right) }()
	_ = client.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pipe stayed open after the client left")
	}
}

// TestBoth_NoHalfClose: connections without CloseWrite are closed right away.
func TestBoth_NoHalfClose(t *testing.T) {
	client, left := net.Pipe()
	right, server := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- Both(left, right) }()
	_ = client.Close()
	if _, err := io.ReadAll(server); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Both = %v", err)
	}
}
