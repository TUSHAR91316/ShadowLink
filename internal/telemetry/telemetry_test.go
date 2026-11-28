package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"testing"
)

func TestWrapDialer_CountsBytesAndCircuits(t *testing.T) {
	var s Stats
	client, server := net.Pipe()
	dial := s.WrapDialer(func(context.Context, string, string) (net.Conn, error) { return client, nil })

	conn, err := dial(context.Background(), "tcp", "example.com:80")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	go func() {
		buf := make([]byte, 5)
		_, _ = io.ReadFull(server, buf)
		_, _ = server.Write([]byte("hi"))
	}()
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := io.ReadFull(conn, make([]byte, 2)); err != nil {
		t.Fatalf("read: %v", err)
	}

	snap := s.Snapshot()
	if snap.BytesUp != 5 || snap.BytesDown != 2 {
		t.Errorf("bytes up/down = %d/%d, want 5/2", snap.BytesUp, snap.BytesDown)
	}
	if snap.CircuitsOK != 1 || snap.ActiveCircuits != 1 {
		t.Errorf("circuits ok/active = %d/%d, want 1/1", snap.CircuitsOK, snap.ActiveCircuits)
	}

	_ = conn.Close()
	_ = conn.Close() // double close must not double-decrement
	if got := s.Snapshot().ActiveCircuits; got != 0 {
		t.Errorf("active circuits after close = %d, want 0", got)
	}
}

func TestWrapDialer_RecordsFailuresButNotCancellations(t *testing.T) {
	var s Stats
	dial := s.WrapDialer(func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no exit nodes found in DHT")
	})

	_, _ = dial(context.Background(), "tcp", "a:1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = dial(ctx, "tcp", "a:1")

	snap := s.Snapshot()
	if snap.CircuitsFailed != 1 {
		t.Errorf("circuits failed = %d, want 1 (cancellations are not failures)", snap.CircuitsFailed)
	}
	if snap.LastError != "no exit nodes found in DHT" {
		t.Errorf("last error = %q", snap.LastError)
	}
}

func TestTrackServed(t *testing.T) {
	var s Stats
	done := s.TrackServed()
	if snap := s.Snapshot(); snap.Served != 1 || snap.ActiveServed != 1 {
		t.Fatalf("served/active = %d/%d, want 1/1", snap.Served, snap.ActiveServed)
	}
	done()
	done()
	if got := s.Snapshot().ActiveServed; got != 0 {
		t.Errorf("active served = %d, want 0", got)
	}
}

func TestMarshalLine(t *testing.T) {
	line := MarshalLine(Snapshot{Phase: "ready", Peers: 3})
	var back Snapshot
	if err := json.Unmarshal([]byte(line), &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.Phase != "ready" || back.Peers != 3 {
		t.Errorf("round trip = %+v", back)
	}
}
