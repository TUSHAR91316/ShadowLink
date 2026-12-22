package network

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeConn struct{ net.Conn }

func newTestFallback(circuitErr error) (*LocalExitFallback, *atomic.Int32, *atomic.Int32, *atomic.Bool) {
	var circuitCalls, directCalls atomic.Int32
	var remote atomic.Bool
	f := &LocalExitFallback{
		life: context.Background(),
		circuit: func(context.Context, string, string) (net.Conn, error) {
			circuitCalls.Add(1)
			if circuitErr != nil {
				return nil, circuitErr
			}
			return fakeConn{}, nil
		},
		hasRemote: func(context.Context) bool { return remote.Load() },
		direct: func(context.Context, string) (net.Conn, error) {
			directCalls.Add(1)
			return fakeConn{}, nil
		},
		recheck: time.Hour,
	}
	return f, &circuitCalls, &directCalls, &remote
}

func TestFallback_UsesCircuitWhenExitExists(t *testing.T) {
	f, circuits, direct, _ := newTestFallback(nil)
	if _, err := f.Dial(context.Background(), "tcp", "example.com:443"); err != nil {
		t.Fatal(err)
	}
	if circuits.Load() != 1 || direct.Load() != 0 || f.Direct() {
		t.Fatalf("circuits=%d direct=%d mode=%v, want circuit only", circuits.Load(), direct.Load(), f.Direct())
	}
}

func TestFallback_GoesDirectWhenNoOtherExit(t *testing.T) {
	f, circuits, direct, _ := newTestFallback(ErrNoExitNodes)
	var changes []bool
	f.onChange = func(v bool) { changes = append(changes, v) }

	for i := 0; i < 3; i++ {
		if _, err := f.Dial(context.Background(), "tcp", "example.com:443"); err != nil {
			t.Fatal(err)
		}
	}
	// Only the first request pays for the empty DHT lookup.
	if circuits.Load() != 1 || direct.Load() != 3 {
		t.Fatalf("circuits=%d direct=%d, want 1 and 3", circuits.Load(), direct.Load())
	}
	if !f.Direct() || len(changes) != 1 || !changes[0] {
		t.Fatalf("direct=%v changes=%v, want one switch to direct", f.Direct(), changes)
	}
}

func TestFallback_OtherCircuitErrorsAreNotMaskedByDirect(t *testing.T) {
	boom := errors.New("all 1 exit node(s) failed")
	f, _, direct, _ := newTestFallback(boom)
	if _, err := f.Dial(context.Background(), "tcp", "example.com:443"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if direct.Load() != 0 || f.Direct() {
		t.Fatal("a failing remote exit must not switch traffic to direct")
	}
}

func TestFallback_ReturnsToCircuitsWhenExitAppears(t *testing.T) {
	f, circuits, _, remote := newTestFallback(ErrNoExitNodes)
	f.recheck = 0
	if _, err := f.Dial(context.Background(), "tcp", "example.com:443"); err != nil {
		t.Fatal(err)
	}
	remote.Store(true)
	f.circuit = func(context.Context, string, string) (net.Conn, error) {
		circuits.Add(1)
		return fakeConn{}, nil
	}
	_, _ = f.Dial(context.Background(), "tcp", "example.com:443") // triggers the background recheck

	deadline := time.Now().Add(2 * time.Second)
	for f.Direct() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.Direct() {
		t.Fatal("still direct after another exit appeared")
	}
	before := circuits.Load()
	if _, err := f.Dial(context.Background(), "tcp", "example.com:443"); err != nil {
		t.Fatal(err)
	}
	if circuits.Load() != before+1 {
		t.Fatal("did not route through a circuit after switching back")
	}
}

func TestDialDirectEgress_RefusesLANAndHidesTarget(t *testing.T) {
	// Force direct egress (as SHADOWLINK_TOR_SOCKS=direct would) so this test
	// exercises the exit guard deterministically instead of depending on
	// whether a Tor daemon happens to be reachable.
	setTorDialerForTest(directEgressDialer{})
	t.Cleanup(func() { setTorDialerForTest(nil) })

	_, err := dialDirectEgress(context.Background(), "192.168.1.10:80")
	if err == nil {
		t.Fatal("dialled a private address directly")
	}
	if got := err.Error(); strings.Contains(got, "192.168.1.10") {
		t.Fatalf("error leaks the destination: %q", got)
	}
}
