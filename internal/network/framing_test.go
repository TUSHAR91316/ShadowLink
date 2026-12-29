package network

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	libp2pnet "github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/protocol"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/shadowlink/core/internal/config"
)

// pipeStream adapts a net.Conn (from net.Pipe) into the full libp2p network.Stream
// interface so we can test libP2PConn locally without a real libp2p host.
// The field is named 'nc' to avoid collision with the Conn() method required by the interface.
type pipeStream struct {
	nc net.Conn
}

// Compile-time check that pipeStream satisfies the full libp2p Stream interface.
var _ libp2pnet.Stream = (*pipeStream)(nil)

// io.Reader / io.Writer / io.Closer
func (p *pipeStream) Read(b []byte) (int, error)  { return p.nc.Read(b) }
func (p *pipeStream) Write(b []byte) (int, error) { return p.nc.Write(b) }
func (p *pipeStream) Close() error                { return p.nc.Close() }

// MuxedStream methods
func (p *pipeStream) CloseWrite() error                                { return p.nc.Close() }
func (p *pipeStream) CloseRead() error                                 { return nil }
func (p *pipeStream) Reset() error                                     { return p.nc.Close() }
func (p *pipeStream) ResetWithError(_ libp2pnet.StreamErrorCode) error { return p.nc.Close() }
func (p *pipeStream) SetDeadline(t time.Time) error                    { return p.nc.SetDeadline(t) }
func (p *pipeStream) SetReadDeadline(t time.Time) error                { return p.nc.SetReadDeadline(t) }
func (p *pipeStream) SetWriteDeadline(t time.Time) error               { return p.nc.SetWriteDeadline(t) }

// Stream-specific metadata methods
func (p *pipeStream) ID() string                      { return "pipe" }
func (p *pipeStream) Protocol() protocol.ID           { return "/test/1.0.0" }
func (p *pipeStream) SetProtocol(_ protocol.ID) error { return nil }
func (p *pipeStream) Stat() libp2pnet.Stats           { return libp2pnet.Stats{} }
func (p *pipeStream) Conn() libp2pnet.Conn            { return nil }
func (p *pipeStream) Scope() libp2pnet.StreamScope    { return nil }

// newStreamPair creates two connected pipeStreams backed by net.Pipe().
func newStreamPair(t testing.TB) (*pipeStream, *pipeStream) {
	t.Helper()
	c1, c2 := net.Pipe()
	t.Cleanup(func() { c1.Close(); c2.Close() })
	return &pipeStream{nc: c1}, &pipeStream{nc: c2}
}

// makeLibP2PConnPair creates two connected libP2PConns with a shared symmetric key.
func makeLibP2PConnPair(t testing.TB) (*libP2PConn, *libP2PConn) {
	t.Helper()
	s1, s2 := newStreamPair(t)
	key := newKey(t)
	return newLibP2PConn(streamAdapter{s1}, key, true),
		newLibP2PConn(streamAdapter{s2}, key, false)
}

// newKey returns a random session key.
func newKey(t testing.TB) []byte {
	t.Helper()
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

// TestFraming_RoundTrip verifies encrypt→frame→transmit→deframe→decrypt works end-to-end.
func TestFraming_RoundTrip(t *testing.T) {
	writer, reader := makeLibP2PConnPair(t)
	message := []byte("framing round-trip test")

	done := make(chan struct{})
	var received []byte
	var readErr error

	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		n, err := reader.Read(buf)
		received = buf[:n]
		readErr = err
	}()

	n, err := writer.Write(message)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if n != len(message) {
		t.Errorf("Write returned %d, want %d", n, len(message))
	}

	<-done
	if readErr != nil {
		t.Fatalf("Read: %v", readErr)
	}
	if !bytes.Equal(received, message) {
		t.Errorf("received %q, want %q", received, message)
	}
}

// TestFraming_MultipleMessages verifies sequential frames are independently decoded.
func TestFraming_MultipleMessages(t *testing.T) {
	writer, reader := makeLibP2PConnPair(t)
	messages := [][]byte{
		[]byte("first"),
		[]byte("second message is longer"),
		[]byte("third!"),
	}

	go func() {
		for _, msg := range messages {
			if _, err := writer.Write(msg); err != nil {
				return
			}
		}
	}()

	buf := make([]byte, 4096)
	for _, want := range messages {
		n, err := reader.Read(buf)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if !bytes.Equal(buf[:n], want) {
			t.Errorf("got %q, want %q", buf[:n], want)
		}
	}
}

// TestFraming_WrongKeyFails verifies AEAD authentication rejects wrong-key decryption.
func TestFraming_WrongKeyFails(t *testing.T) {
	s1, s2 := newStreamPair(t)
	rightKey := newKey(t)
	wrongKey := newKey(t)

	writer := newLibP2PConn(streamAdapter{s1}, rightKey, true)
	reader := newLibP2PConn(streamAdapter{s2}, wrongKey, false)

	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		_, err := reader.Read(buf)
		done <- err
	}()

	writer.Write([]byte("secret payload"))
	if err := <-done; err == nil {
		t.Error("Read with wrong key must return a decryption error")
	}
}

// TestFraming_LargePayload verifies framing handles payloads larger than typical MTUs.
func TestFraming_LargePayload(t *testing.T) {
	writer, reader := makeLibP2PConnPair(t)
	large := make([]byte, 32*1024) // 32 KB
	for i := range large {
		large[i] = byte(i % 251)
	}

	var received []byte
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64*1024)
		n, _ := io.ReadFull(reader, buf[:len(large)])
		received = buf[:n]
	}()

	if _, err := writer.Write(large); err != nil {
		t.Fatalf("Write large: %v", err)
	}
	<-done

	if !bytes.Equal(received, large) {
		t.Error("large payload round-trip mismatch")
	}
}

// TestFraming_NestedLayers simulates a full 3-hop circuit:
// Entry wraps with ExitKey then RelayKey -> Relay peels RelayKey -> Exit peels ExitKey.
func TestFraming_NestedLayers(t *testing.T) {
	// Pair 1: Entry <-> Relay
	entryStream, relayStreamIn := newStreamPair(t)
	// Pair 2: Relay <-> Exit
	relayStreamOut, exitStream := newStreamPair(t)

	relayKey := newKey(t)
	exitKey := newKey(t)

	// 1. Entry side: nested conn (relayKey inner, exitKey outer)
	entryRelayConn := newLibP2PConn(streamAdapter{entryStream}, relayKey, true)
	entryExitConn := newLibP2PConn(entryRelayConn, exitKey, true)

	// 2. Relay side: peels relayKey and bridges to relayStreamOut
	relayInConn := newLibP2PConn(streamAdapter{relayStreamIn}, relayKey, false)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := relayInConn.Read(buf)
			if err != nil {
				return
			}
			if _, err := relayStreamOut.Write(buf[:n]); err != nil {
				return
			}
		}
	}()

	// 3. Exit side: peels exitKey
	exitConn := newLibP2PConn(streamAdapter{exitStream}, exitKey, false)

	message := []byte("hello from 3-hop onion circuit!")
	done := make(chan struct{})
	var received []byte
	var readErr error

	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		n, err := exitConn.Read(buf)
		received = buf[:n]
		readErr = err
	}()

	if _, err := entryExitConn.Write(message); err != nil {
		t.Fatalf("Write through nested onion conn: %v", err)
	}

	<-done
	if readErr != nil {
		t.Fatalf("Read on exit node: %v", readErr)
	}
	if !bytes.Equal(received, message) {
		t.Errorf("got %q, want %q", received, message)
	}
}

// BenchmarkFraming_Throughput_4KB measures single-layer framing read/write throughput per operation.
func BenchmarkFraming_Throughput_4KB(b *testing.B) {
	writer, reader := makeLibP2PConnPair(b)
	payload := make([]byte, 4096)
	readBuf := make([]byte, 4096)
	b.SetBytes(int64(len(payload)))

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < b.N; i++ {
			if _, err := writer.Write(payload); err != nil {
				return
			}
		}
	}()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := io.ReadFull(reader, readBuf); err != nil {
			b.Fatalf("ReadFull: %v", err)
		}
	}
	<-done
}

// TestFraming_ConcurrentFullDuplex verifies that two endpoints can read and write simultaneously
// without data races or frame buffer corruption.
func TestFraming_ConcurrentFullDuplex(t *testing.T) {
	connA, connB := makeLibP2PConnPair(t)
	const numMessages = 50
	msgA := []byte("hello from endpoint A")
	msgB := []byte("greetings from endpoint B")

	var wg sync.WaitGroup
	wg.Add(4)

	// Goroutine 1: write A -> B
	go func() {
		defer wg.Done()
		for i := 0; i < numMessages; i++ {
			if _, err := connA.Write(msgA); err != nil {
				t.Errorf("connA.Write: %v", err)
				return
			}
		}
	}()

	// Goroutine 2: read on B from A
	go func() {
		defer wg.Done()
		buf := make([]byte, 1024)
		for i := 0; i < numMessages; i++ {
			n, err := connB.Read(buf)
			if err != nil {
				t.Errorf("connB.Read: %v", err)
				return
			}
			if !bytes.Equal(buf[:n], msgA) {
				t.Errorf("connB got %q, want %q", buf[:n], msgA)
				return
			}
		}
	}()

	// Goroutine 3: write B -> A
	go func() {
		defer wg.Done()
		for i := 0; i < numMessages; i++ {
			if _, err := connB.Write(msgB); err != nil {
				t.Errorf("connB.Write: %v", err)
				return
			}
		}
	}()

	// Goroutine 4: read on A from B
	go func() {
		defer wg.Done()
		buf := make([]byte, 1024)
		for i := 0; i < numMessages; i++ {
			n, err := connA.Read(buf)
			if err != nil {
				t.Errorf("connA.Read: %v", err)
				return
			}
			if !bytes.Equal(buf[:n], msgB) {
				t.Errorf("connA got %q, want %q", buf[:n], msgB)
				return
			}
		}
	}()

	wg.Wait()
}

// TestFraming_InvalidFrameLength verifies that malformed frame lengths (< 40 bytes or > MaxFrameSize)
// are rejected before attempting unwrap or buffer allocation.
func TestFraming_InvalidFrameLength(t *testing.T) {
	s1, s2 := newStreamPair(t)
	key := newKey(t)
	conn := newLibP2PConn(streamAdapter{s2}, key, false)

	// Inject a frame length header of 10 bytes (too small for 24-byte nonce + 16-byte Poly1305 tag)
	var badLen [4]byte
	binary.BigEndian.PutUint32(badLen[:], 10)
	go func() {
		_, _ = s1.Write(badLen[:])
	}()

	buf := make([]byte, 100)
	_, err := conn.Read(buf)
	if err == nil {
		t.Fatal("expected error on too-short frame length, got nil")
	}
}

// TestNewConn_InvalidKeyPanics verifies that passing invalid key material panics.
func TestNewConn_InvalidKeyPanics(t *testing.T) {
	s1, _ := newStreamPair(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic when constructing libP2PConn with invalid key length, got none")
		}
	}()
	badKey := []byte("short-key")
	_ = newLibP2PConn(streamAdapter{s1}, badKey, true)
}

// TestCryptoShuffle verifies that cryptoShuffle permutes elements without losing or corrupting them.
func TestCryptoShuffle(t *testing.T) {
	orig := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	shuffled := make([]int, len(orig))
	copy(shuffled, orig)

	cryptoShuffle(shuffled)

	if len(shuffled) != len(orig) {
		t.Fatalf("length changed: got %d, want %d", len(shuffled), len(orig))
	}

	counts := make(map[int]int)
	for _, v := range shuffled {
		counts[v]++
	}
	for _, v := range orig {
		if counts[v] != 1 {
			t.Errorf("element %d count = %d, want 1", v, counts[v])
		}
	}
}

// TestFraming_WriteLargerThanMaxFrame verifies that a single Write larger than
// config.MaxFrameSize is split into valid frames instead of producing a frame
// the receiver rejects as a protocol violation.
func TestFraming_WriteLargerThanMaxFrame(t *testing.T) {
	writer, reader := makeLibP2PConnPair(t)
	large := make([]byte, 3*config.MaxFrameSize+123)
	for i := range large {
		large[i] = byte(i % 253)
	}

	errCh := make(chan error, 1)
	go func() {
		n, err := writer.Write(large)
		if err == nil && n != len(large) {
			err = io.ErrShortWrite
		}
		errCh <- err
	}()

	received := make([]byte, len(large))
	if _, err := io.ReadFull(reader, received); err != nil {
		t.Fatalf("ReadFull: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !bytes.Equal(received, large) {
		t.Error("oversized payload round-trip mismatch")
	}
}

// TestFraming_NestedLargeWrite verifies an oversized write through a two-layer
// (relay + exit) conn stack, where the inner conn re-frames the outer frames.
func TestFraming_NestedLargeWrite(t *testing.T) {
	s1, s2 := newStreamPair(t)
	relayKey := newKey(t)
	exitKey := newKey(t)

	entry := newLibP2PConn(newLibP2PConn(streamAdapter{s1}, relayKey, true), exitKey, true)
	exit := newLibP2PConn(newLibP2PConn(streamAdapter{s2}, relayKey, false), exitKey, false)

	large := make([]byte, 2*config.MaxFrameSize)
	for i := range large {
		large[i] = byte(i % 241)
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := entry.Write(large)
		errCh <- err
	}()

	received := make([]byte, len(large))
	if _, err := io.ReadFull(exit, received); err != nil {
		t.Fatalf("ReadFull: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !bytes.Equal(received, large) {
		t.Error("nested oversized payload round-trip mismatch")
	}
}

// TestFraming_SteadyStateZeroAllocs guards the zero-allocation framing claim:
// once the internal buffers have grown, the per-frame Read and Write hot paths
// must not touch the heap. A regression here shows up as GC pressure on busy
// relay and exit nodes (e.g. a stack buffer escaping through an interface call).
//
// Each phase uses its own conn pair: net.Pipe is synchronous, so a background
// feeder/drain goroutine is required, and an in-flight Write on one pair must
// never interleave with measurements on another.
func TestFraming_SteadyStateZeroAllocs(t *testing.T) {
	payload := make([]byte, 4096)
	readBuf := make([]byte, 4096)

	// ── Read path: decrypt + deframe must not allocate. ──
	func() {
		writer, reader := makeLibP2PConnPair(t)
		stop := make(chan struct{})
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := writer.Write(payload); err != nil {
					return
				}
			}
		}()

		readFrame := func() {
			if _, err := io.ReadFull(reader, readBuf); err != nil {
				t.Fatalf("read: %v", err)
			}
		}
		readFrame() // warm up: first frames grow frameBuf
		readFrame()

		if n := testing.AllocsPerRun(200, readFrame); n != 0 {
			t.Errorf("Read hot path: %.1f allocs/op, want 0", n)
		}
		// close(stop): the feeder may still be blocked in Write until the
		// test cleanup closes the pipe; it shares no state with other phases.
		close(stop)
	}()

	// ── Write path: encrypt + frame must not allocate. ──
	func() {
		writer, reader := makeLibP2PConnPair(t)
		stop := make(chan struct{})
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := io.ReadFull(reader, readBuf); err != nil {
					return
				}
			}
		}()

		writeFrame := func() {
			if _, err := writer.Write(payload); err != nil {
				t.Fatalf("write: %v", err)
			}
		}
		writeFrame() // warm up: first frames grow writeBuf
		writeFrame()

		if n := testing.AllocsPerRun(200, writeFrame); n != 0 {
			t.Errorf("Write hot path: %.1f allocs/op, want 0", n)
		}
		close(stop)
	}()
}

// captureConn records what is written, so a test can deliver it as it likes.
type captureConn struct {
	net.Conn
	buf bytes.Buffer
}

func (c *captureConn) Write(b []byte) (int, error) { return c.buf.Write(b) }
func (c *captureConn) Read(b []byte) (int, error)  { return c.buf.Read(b) }

// TestFraming_RejectsReplayReorderAndReflection covers what a hostile relay can
// do with frames it cannot decrypt.
func TestFraming_RejectsReplayReorderAndReflection(t *testing.T) {
	key := newKey(t)
	var wire captureConn
	sender := newLibP2PConn(&wire, key, true)
	frame := func(msg string) []byte {
		if _, err := sender.Write([]byte(msg)); err != nil {
			t.Fatal(err)
		}
		return append([]byte(nil), wire.buf.Next(wire.buf.Len())...)
	}
	first, second := frame("one"), frame("two")

	read := func(initiator bool, frames ...[]byte) error {
		c := newLibP2PConn(&captureConn{buf: *bytes.NewBuffer(bytes.Join(frames, nil))}, key, initiator)
		for range frames {
			if _, err := c.Read(make([]byte, 16)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := read(false, first, second); err != nil {
		t.Fatalf("frames in order: %v", err)
	}
	if read(false, first, first) == nil {
		t.Error("accepted a repeated frame")
	}
	if read(false, second) == nil {
		t.Error("accepted a frame out of order")
	}
	if read(true, first) == nil {
		t.Error("accepted its own frame reflected back")
	}
}
