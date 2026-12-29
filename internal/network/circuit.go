package network

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"slices"
	"sync"
	"time"

	libp2pnet "github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/shadowlink/core/internal/config"
	"github.com/shadowlink/core/internal/crypto"
	"github.com/shadowlink/core/internal/discovery"
	"github.com/shadowlink/core/internal/pipe"
)

// relayConnectError means the relay itself could not be reached, as opposed to a
// failure further along the path that may be the relay's or the exit's fault.
type relayConnectError struct {
	err error
}

func (e *relayConnectError) Error() string { return e.err.Error() }
func (e *relayConnectError) Unwrap() error { return e.err }

// ErrNoWorkingRelay means relays are known but none carried the connection. The
// relay hop is not skipped then: a hostile relay could otherwise fail on purpose
// to expose the user's IP address to the exit.
var ErrNoWorkingRelay = errors.New("no relay could carry this connection")

var (
	// errTargetFailed means the exit works but could not reach the site. No peer
	// is at fault, so nothing is evicted and no other exit is tried.
	errTargetFailed = errors.New("the exit could not reach this site")
	// errEgressDown means the exit has no way out to the internet (Tor is down).
	errEgressDown = errors.New("the exit has no internet access")
)

// ErrNoExitNodes means the DHT lookup found no exit node other than this one.
var ErrNoExitNodes = errors.New("no exit nodes found in DHT")

const (
	// handshakeTimeout bounds how long a serving node waits for its peer's handshake.
	handshakeTimeout = 15 * time.Second

	// entryHandshakeTimeout bounds the entry's side of one circuit handshake. It
	// is longer than relayExtendTimeout, so the relay gives up first.
	entryHandshakeTimeout = 10 * time.Second

	// relayExtendTimeout bounds a relay's search for, and connection to, the exit.
	relayExtendTimeout = 8 * time.Second

	// egressReplyTimeout is how long the entry waits for the exit to report on
	// the target. It is longer than egressDialTimeout plus the Tor probe.
	egressReplyTimeout = 25 * time.Second

	// maxPathFailures is how many different paths a peer may fail on before it is
	// blamed. One failed relay → exit path does not show which of the two broke it.
	maxPathFailures = 2
)

// cryptoShuffle performs a cryptographically secure Fisher-Yates shuffle using crypto/rand
// to eliminate selection bias and prevent passive traffic analysis attacks against routing paths.
func cryptoShuffle[T any](slice []T) {
	for i := len(slice) - 1; i > 0; i-- {
		j, err := randIndex(uint64(i + 1))
		if err != nil {
			log.Printf("cryptoShuffle: CSPRNG error during shuffle: %v", err)
			return
		}
		slice[i], slice[j] = slice[j], slice[i]
	}
}

// randIndex returns an unbiased index in [0, n) from a 64-bit CSPRNG draw.
// Rejection sampling discards the short tail that would bias the modulo, and
// unlike big.Int-based rand.Int it performs no heap allocation.
func randIndex(n uint64) (uint64, error) {
	if n == 0 {
		return 0, errors.New("randIndex: n must be positive")
	}
	limit := ^uint64(0) - (^uint64(0) % n)
	var buf [8]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			return 0, err
		}
		v := binary.LittleEndian.Uint64(buf[:])
		if v < limit {
			return v % n, nil
		}
	}
}

// DialCircuit builds an encrypted circuit to targetAddr:
//
//   - Entry → Relay → Exit when any relay is known. If none of them works the
//     dial fails with ErrNoWorkingRelay instead of skipping the hop.
//   - Entry → Exit only when no relay is online at all. That exit sees both the
//     user's IP and the destination, so onNoRelay tells the UI to say so.
//
// Peers are picked with a cryptographically secure shuffle so that an observer
// cannot predict the path. The entry agrees on separate keys with the relay and
// the exit, and the exit proves its identity, so the relay never sees plaintext.
func DialCircuit(ctx context.Context, ds *discovery.DiscoveryService, targetAddr string, onNoRelay func(bool)) (net.Conn, error) {
	// Do not log the destination: even local logs can reveal a user's browsing history.
	log.Printf("DialCircuit: building circuit")

	// Reject unencodable targets up front so they are not blamed on (and evicted
	// from the cache as) failing exit nodes.
	if err := validateTarget(targetAddr); err != nil {
		return nil, err
	}

	// Bound the whole circuit build. The SOCKS5 server passes a context with no
	// deadline, so without this a black-holed peer could stall a client forever.
	ctx, cancel := context.WithTimeout(ctx, config.DefaultConnectionTimeout)
	defer cancel()

	// Look up both roles at once. The relay lookup must finish: treating a slow
	// one as "no relays" would silently expose the user's IP to the exit.
	var exits, relays []peer.AddrInfo
	var exitErr, relayErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		exits, exitErr = ds.FindPeers(ctx, config.RendezvousExit)
	}()
	go func() {
		defer wg.Done()
		relays, relayErr = ds.FindPeers(ctx, config.RendezvousRelay)
	}()
	wg.Wait()

	if exitErr != nil {
		return nil, fmt.Errorf("exit node lookup failed: %w", exitErr)
	}
	if len(exits) == 0 {
		return nil, ErrNoExitNodes
	}
	if relayErr != nil {
		return nil, fmt.Errorf("relay node lookup failed: %w", relayErr)
	}
	if len(relays) == 0 && ds.SeenRecently(config.RendezvousRelay) {
		return nil, ErrNoWorkingRelay // they were there, but failed and were evicted
	}
	cryptoShuffle(exits)
	cryptoShuffle(relays)

	paths := relayPaths(relays, exits)
	onNoRelay(len(paths) == 0)
	if len(paths) == 0 {
		log.Printf("No relay is online — using a direct Entry→Exit circuit; the exit can see this device's IP")
		return dialDirect(ctx, ds, exits, targetAddr)
	}
	return dialViaRelay(ctx, ds, paths, targetAddr)
}

// relayPath is one relay and exit to try together.
type relayPath struct{ relay, exit peer.AddrInfo }

// relayPaths lists every relay/exit pair of two different nodes, ordered so that
// neighbouring entries differ in both hops: one bad peer then costs one attempt
// before the next path avoids it.
func relayPaths(relays, exits []peer.AddrInfo) []relayPath {
	paths := make([]relayPath, 0, len(relays)*len(exits))
	for shift := range exits {
		for i, relay := range relays {
			if exit := exits[(i+shift)%len(exits)]; relay.ID != exit.ID {
				paths = append(paths, relayPath{relay, exit})
			}
		}
	}
	return paths
}

// dialViaRelay tries paths in order until one reaches the target.
func dialViaRelay(ctx context.Context, ds *discovery.DiscoveryService, paths []relayPath, targetAddr string) (net.Conn, error) {
	failures := make(map[peer.ID]int)
	blame := func(rendezvous string, id peer.ID, n int) {
		if failures[id] += n; failures[id] >= maxPathFailures {
			ds.InvalidatePeer(rendezvous, id)
		}
	}

	// When a path fails without saying which hop broke it, both are suspects. With
	// only one relay (or exit) to choose from, dropping it would end the dial, so
	// the other hop takes the blame.
	relayBlame, exitBlame := 1, 1
	if !slices.ContainsFunc(paths, func(p relayPath) bool { return p.relay.ID != paths[0].relay.ID }) {
		relayBlame, exitBlame = 0, maxPathFailures
	} else if !slices.ContainsFunc(paths, func(p relayPath) bool { return p.exit.ID != paths[0].exit.ID }) {
		relayBlame, exitBlame = maxPathFailures, 0
	}

	var lastErr error
	for _, p := range paths {
		if failures[p.relay.ID] >= maxPathFailures || failures[p.exit.ID] >= maxPathFailures {
			continue
		}
		conn, err := tryViaRelay(ctx, ds, p.relay, p.exit, targetAddr)
		if err == nil {
			log.Printf("3-hop circuit established: Entry -> %s -> %s -> Target", p.relay.ID, p.exit.ID)
			return conn, nil
		}
		if errors.Is(err, errTargetFailed) {
			return nil, err
		}
		if ctx.Err() != nil {
			// Out of time budget — the peers are not at fault, so keep them cached.
			return nil, fmt.Errorf("circuit build aborted: %w", err)
		}
		log.Printf("Relay %s -> Exit %s failed: %v", p.relay.ID, p.exit.ID, err)
		lastErr = err

		var relayErr *relayConnectError
		switch {
		case errors.As(err, &relayErr), errors.Is(err, crypto.ErrPeerNotAuthentic):
			blame(config.RendezvousRelay, p.relay.ID, maxPathFailures)
		case errors.Is(err, errEgressDown):
			blame(config.RendezvousExit, p.exit.ID, maxPathFailures)
		default:
			blame(config.RendezvousRelay, p.relay.ID, relayBlame)
			blame(config.RendezvousExit, p.exit.ID, exitBlame)
		}
	}
	return nil, fmt.Errorf("%w: %w", ErrNoWorkingRelay, lastErr)
}

// openStream connects to a peer and opens a ShadowLink stream, giving up after
// config.PeerConnectTimeout so the caller can move on to another peer.
func openStream(ctx context.Context, ds *discovery.DiscoveryService, p peer.AddrInfo) (libp2pnet.Stream, error) {
	ctx, cancel := context.WithTimeout(ctx, config.PeerConnectTimeout)
	defer cancel()
	if err := ds.Host.Connect(ctx, p); err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	s, err := ds.Host.NewStream(ctx, p.ID, config.ProtocolID)
	if err != nil {
		return nil, fmt.Errorf("open stream: %w", err)
	}
	return s, nil
}

// tryViaRelay builds a true 3-hop onion circuit: Entry → Relay → Exit.
//
// Protocol:
//  1. Connect to the relay and send "EXTEND\n<ExitPeerID>\n" in plaintext.
//  2. ECDH with the relay (Entry = INITIATOR) → relayKey using HKDFInfoRelay.
//  3. The relay connects to the exit and bridges the raw byte stream transparently.
//  4. openExitSession through relayConn: "CONNECT\n", ECDH with the exit → exitKey,
//     then the target record encrypted with exitKey. The relay only ever sees the
//     bare CONNECT line and exit-encrypted bytes — never the destination.
//  5. Return a nested libP2PConn: inner is relayConn (relayKey), outer adds exitKey.
func tryViaRelay(ctx context.Context, ds *discovery.DiscoveryService, relay, exit peer.AddrInfo, targetAddr string) (net.Conn, error) {
	stream, err := openStream(ctx, ds, relay)
	if err != nil {
		return nil, &relayConnectError{err: fmt.Errorf("relay: %w", err)}
	}

	// Set deadline during circuit handshake so unresponsive peers fail fast.
	_ = stream.SetDeadline(time.Now().Add(entryHandshakeTimeout))

	// resetOnError ensures the underlying stream is always torn down on failure.
	success := false
	defer func() {
		if !success {
			_ = stream.Reset()
		}
	}()

	// Step 1: Tell the relay which exit peer to extend to.
	if _, err := fmt.Fprintf(stream, "%s\n%s\n", config.ExtendHeader, exit.ID.String()); err != nil {
		return nil, &relayConnectError{err: fmt.Errorf("write EXTEND header: %w", err)}
	}

	// Step 2: ECDH with the relay using HKDFInfoRelay.
	relayKey, err := crypto.PerformECDHWithInfo(stream, config.HKDFInfoRelay)
	if err != nil {
		return nil, &relayConnectError{err: fmt.Errorf("ECDH with relay: %w", err)}
	}

	// relayConn: all traffic is encrypted with relayKey before hitting the wire.
	relayConn := newLibP2PConn(streamAdapter{stream}, relayKey, true)

	// Steps 3-4: exit handshake proxied through the relay tunnel. The returned conn
	// nests the exitKey layer on top of the relayKey layer.
	exitConn, err := openExitSession(ctx, relayConn, exit.ID, targetAddr)
	if err != nil {
		return nil, err
	}

	// Clear handshake deadline for normal streaming transfer.
	_ = stream.SetDeadline(time.Time{})

	success = true
	return exitConn, nil
}

// dialDirect builds a 1-hop Entry→Exit circuit (fallback when no relays are available).
func dialDirect(ctx context.Context, ds *discovery.DiscoveryService, exits []peer.AddrInfo, targetAddr string) (net.Conn, error) {
	var lastErr error
	for _, exitNode := range exits {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("circuit build aborted: %w", err)
		}
		conn, err := tryDirect(ctx, ds, exitNode, targetAddr)
		if errors.Is(err, errTargetFailed) {
			return nil, err
		}
		if err != nil {
			log.Printf("Exit node %s failed: %v, trying next...", exitNode.ID, err)
			lastErr = err
			if ctx.Err() != nil {
				return nil, fmt.Errorf("circuit build aborted: %w", err)
			}
			ds.InvalidatePeer(config.RendezvousExit, exitNode.ID)
			continue
		}
		log.Printf("Direct circuit established to exit %s", exitNode.ID)
		return conn, nil
	}
	return nil, fmt.Errorf("all %d exit node(s) failed: %w", len(exits), lastErr)
}

// tryDirect opens a 1-hop encrypted stream directly to an exit node.
func tryDirect(ctx context.Context, ds *discovery.DiscoveryService, exitNode peer.AddrInfo, targetAddr string) (net.Conn, error) {
	stream, err := openStream(ctx, ds, exitNode)
	if err != nil {
		return nil, fmt.Errorf("exit: %w", err)
	}

	_ = stream.SetDeadline(time.Now().Add(entryHandshakeTimeout))

	success := false
	defer func() {
		if !success {
			_ = stream.Reset()
		}
	}()

	exitConn, err := openExitSession(ctx, streamAdapter{stream}, exitNode.ID, targetAddr)
	if err != nil {
		return nil, err
	}

	// Clear handshake deadline
	_ = stream.SetDeadline(time.Time{})

	success = true
	return exitConn, nil
}

// openExitSession runs the entry side of the exit handshake over conn — the raw
// stream for a direct circuit, or the relay-encrypted tunnel for a 3-hop circuit:
//
//  1. "CONNECT\n" (no destination).
//  2. X25519 ECDH with the exit → exitKey using HKDFInfoExit. The exit signs the
//     exchange with the key behind exitID, so a relay cannot answer in its place.
//  3. The fixed-size target record, encrypted with exitKey.
//  4. One status byte from the exit: whether it reached the target.
//
// Because the destination is only ever sent under the exit's key, a relay
// bridging conn learns neither the target nor (thanks to padding) its length.
func openExitSession(ctx context.Context, conn net.Conn, exitID peer.ID, targetAddr string) (*libP2PConn, error) {
	exitPub, err := exitID.ExtractPublicKey()
	if err != nil {
		return nil, fmt.Errorf("exit identity: %w", err)
	}
	if _, err := fmt.Fprintf(conn, "%s\n", config.ConnectHeader); err != nil {
		return nil, fmt.Errorf("write CONNECT header: %w", err)
	}
	exitKey, err := crypto.PerformSignedECDH(conn, config.HKDFInfoExit, exitPub)
	if err != nil {
		return nil, fmt.Errorf("ECDH with exit: %w", err)
	}
	exitConn := newLibP2PConn(conn, exitKey, true)
	if err := writeTargetRecord(exitConn, targetAddr); err != nil {
		return nil, fmt.Errorf("send target to exit: %w", err)
	}

	// Reaching the target may take far longer than the handshake (a cold Tor
	// circuit), but never longer than the caller is prepared to wait.
	deadline := time.Now().Add(egressReplyTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if err := readEgressStatus(exitConn); err != nil {
		return nil, err
	}
	return exitConn, nil
}

// Status bytes the exit sends once it has tried to reach the target.
const (
	egressOK byte = iota
	egressTargetFailed
	egressDown
)

// readEgressStatus waits for the exit's report on the target.
func readEgressStatus(r io.Reader) error {
	var status [1]byte
	if _, err := io.ReadFull(r, status[:]); err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return errTargetFailed
		}
		return fmt.Errorf("read exit status: %w", err)
	}
	switch status[0] {
	case egressOK:
		return nil
	case egressDown:
		return errEgressDown
	default:
		return errTargetFailed
	}
}

// validateTarget reports whether addr fits in a target record.
func validateTarget(addr string) error {
	if addr == "" || len(addr) > config.TargetRecordSize-2 {
		return fmt.Errorf("invalid target address length %d (must be 1-%d bytes)", len(addr), config.TargetRecordSize-2)
	}
	return nil
}

// writeTargetRecord sends addr as one padded [2-byte BE length][addr][zeros] record.
func writeTargetRecord(w io.Writer, addr string) error {
	if err := validateTarget(addr); err != nil {
		return err
	}
	var rec [config.TargetRecordSize]byte
	binary.BigEndian.PutUint16(rec[:2], uint16(len(addr))) // #nosec G115 -- bounded by validateTarget
	copy(rec[2:], addr)
	_, err := w.Write(rec[:])
	return err
}

// readTargetRecord reads and decodes a record produced by writeTargetRecord.
func readTargetRecord(r io.Reader) (string, error) {
	var rec [config.TargetRecordSize]byte
	if _, err := io.ReadFull(r, rec[:]); err != nil {
		return "", fmt.Errorf("read target record: %w", err)
	}
	n := int(binary.BigEndian.Uint16(rec[:2]))
	if n == 0 || n > len(rec)-2 {
		return "", fmt.Errorf("invalid target record length %d", n)
	}
	return string(rec[2 : 2+n]), nil
}

// ─── Stream / Conn Adapters ──────────────────────────────────────────────────

// streamAdapter makes a libp2p network.Stream satisfy net.Conn by adding
// stub LocalAddr/RemoteAddr methods. libp2p streams expose full I/O but
// intentionally omit these TCP-centric fields. The stub addresses use the
// non-nil unspecified IP: SOCKS5 servers encode the outgoing connection's local
// address into the success reply and fail (closing the client connection) when
// the IP is nil.
type streamAdapter struct {
	libp2pnet.Stream
}

func (s streamAdapter) LocalAddr() net.Addr  { return &net.TCPAddr{IP: net.IPv4zero} }
func (s streamAdapter) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero} }

// ─── libP2PConn ──────────────────────────────────────────────────────────────

// frameOverhead is the per-frame AEAD cost: 24-byte XChaCha20 nonce + 16-byte Poly1305 tag.
const frameOverhead = chacha20poly1305.NonceSizeX + chacha20poly1305.Overhead

// maxWriteChunk is the largest plaintext carried by a single frame. Keeping it at half
// of config.MaxFrameSize leaves room for the frame's own header and overhead.
const maxWriteChunk = config.MaxFrameSize / 2

// frameSeq is the associated data that numbers the frames of one direction:
// [direction][8-byte BE counter]. It is authenticated but never sent. A repeated,
// dropped or reordered frame fails to decrypt, and so does a frame reflected back
// to its sender, since both directions share one key.
type frameSeq [9]byte

func newFrameSeq(fromInitiator bool) (s frameSeq) {
	if fromInitiator {
		s[0] = 1
	}
	return s
}

func (s *frameSeq) next() {
	binary.BigEndian.PutUint64(s[1:], binary.BigEndian.Uint64(s[1:])+1)
}

// libP2PConn wraps any net.Conn with one layer of encryption and 4-byte
// big-endian length-prefix framing. A circuit through a relay nests two of them.
//
// Separate read and write locks allow full-duplex I/O. The buffers are struct
// fields so the steady state allocates nothing; headerBuf in particular would
// escape to the heap through io.ReadFull if it were a local array.
type libP2PConn struct {
	net.Conn
	aead cipher.AEAD

	readMu    sync.Mutex
	readSeq   frameSeq
	readBuf   []byte
	frameBuf  []byte
	headerBuf [4]byte

	writeMu  sync.Mutex
	writeSeq frameSeq
	writeBuf []byte
}

// newLibP2PConn encrypts conn with key, which must come from a completed key
// exchange. initiator tells the two ends apart: the entry is always true.
func newLibP2PConn(conn net.Conn, key []byte, initiator bool) *libP2PConn {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		panic(fmt.Sprintf("newLibP2PConn: %v", err)) // only a wrong key length, a programming error
	}
	return &libP2PConn{
		Conn:     conn,
		aead:     aead,
		readSeq:  newFrameSeq(!initiator),
		writeSeq: newFrameSeq(initiator),
	}
}

// CloseWrite tells the far end that this side has finished sending.
func (c *libP2PConn) CloseWrite() error { return pipe.CloseWrite(c.Conn) }

// Read decrypts the next frame and copies the plaintext into b.
// Partial reads are buffered in readBuf and served on subsequent calls.
func (c *libP2PConn) Read(b []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	// Drain any leftover plaintext from a prior partial read.
	if len(c.readBuf) > 0 {
		n := copy(b, c.readBuf)
		c.readBuf = c.readBuf[n:]
		return n, nil
	}

	if _, err := io.ReadFull(c.Conn, c.headerBuf[:]); err != nil {
		return 0, err
	}
	frameLen := binary.BigEndian.Uint32(c.headerBuf[:])

	// Enforce frame size bounds (minimum: 24-byte nonce + 16-byte Poly1305 AEAD tag).
	if frameLen < frameOverhead || frameLen > config.MaxFrameSize {
		return 0, fmt.Errorf("invalid frame length %d (must be between %d and %d): possible protocol violation", frameLen, frameOverhead, config.MaxFrameSize)
	}

	// Grow the reusable frameBuf only when the incoming frame is larger than any seen so far.
	if cap(c.frameBuf) < int(frameLen) {
		c.frameBuf = make([]byte, frameLen)
	}
	frame := c.frameBuf[:frameLen]
	if _, err := io.ReadFull(c.Conn, frame); err != nil {
		return 0, err
	}

	plaintext, err := crypto.DecryptWithAEADInPlace(c.aead, frame, c.readSeq[:])
	if err != nil {
		return 0, err
	}
	c.readSeq.next()

	n := copy(b, plaintext)
	if n < len(plaintext) {
		// plaintext aliases frameBuf; copy the tail into the reusable readBuf.
		c.readBuf = append(c.readBuf[:0], plaintext[n:]...)
	}
	return n, nil
}

// Write encrypts b and sends it as one or more framed messages:
// [4-byte BE length][ciphertext].
//
// Payloads larger than maxWriteChunk are split across several frames, because the
// receiver rejects any frame above config.MaxFrameSize as a protocol violation.
func (c *libP2PConn) Write(b []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	written := 0
	for written < len(b) {
		chunk := b[written:min(len(b), written+maxWriteChunk)]
		if err := c.writeFrame(chunk); err != nil {
			return written, err
		}
		written += len(chunk)
	}
	return written, nil
}

// writeFrame encrypts p and writes it as a single frame.
// The caller must hold writeMu.
func (c *libP2PConn) writeFrame(p []byte) error {
	needed := 4 + len(p) + frameOverhead
	if cap(c.writeBuf) < needed {
		c.writeBuf = make([]byte, needed)
	}
	frame := c.writeBuf[:needed]
	// #nosec G115 -- len(p) <= maxWriteChunk, far below MaxUint32.
	binary.BigEndian.PutUint32(frame[:4], uint32(len(p)+frameOverhead))
	// frame[4:] has exactly the needed capacity, so the ciphertext lands in place.
	if _, err := crypto.EncryptWithAEAD(c.aead, p, frame[4:4], c.writeSeq[:]); err != nil {
		return fmt.Errorf("encryption failed: %w", err)
	}
	c.writeSeq.next()

	_, err := c.Conn.Write(frame)
	return err
}
