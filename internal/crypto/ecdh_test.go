package crypto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"

	ic "github.com/libp2p/go-libp2p/core/crypto"
)

// pipeReadWriter is a synchronous, in-process io.ReadWriter backed by two
// byte pipes — one for each direction of an ECDH exchange.
type pipeReadWriter struct {
	r io.Reader
	w io.Writer
}

func (p *pipeReadWriter) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeReadWriter) Write(b []byte) (int, error) { return p.w.Write(b) }

// makePair creates a symmetric pair of connected pipeReadWriters.
func makePair() (*pipeReadWriter, *pipeReadWriter) {
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	return &pipeReadWriter{r: r1, w: w2}, &pipeReadWriter{r: r2, w: w1}
}

// TestECDH_SharedSecretMatches verifies that initiator and responder derive
// the same shared secret (the fundamental correctness property of ECDH).
func TestECDH_SharedSecretMatches(t *testing.T) {
	initiatorSide, responderSide := makePair()

	var initiatorKey, responderKey []byte
	var initiatorErr, responderErr error

	done := make(chan struct{})
	go func() {
		responderKey, responderErr = RespondECDHWithInfo(responderSide, "test")
		close(done)
	}()

	initiatorKey, initiatorErr = PerformECDHWithInfo(initiatorSide, "test")
	<-done

	if initiatorErr != nil {
		t.Fatalf("PerformECDH error: %v", initiatorErr)
	}
	if responderErr != nil {
		t.Fatalf("RespondECDH error: %v", responderErr)
	}
	if !bytes.Equal(initiatorKey, responderKey) {
		t.Errorf("shared secrets do not match:\n  initiator: %x\n  responder: %x", initiatorKey, responderKey)
	}
}

// TestECDH_KeyLength verifies the derived shared secret is exactly 32 bytes
// (the required size for ChaCha20-Poly1305).
func TestECDH_KeyLength(t *testing.T) {
	a, b := makePair()
	var key []byte
	done := make(chan struct{})
	go func() { RespondECDHWithInfo(b, "test"); close(done) }()
	key, _ = PerformECDHWithInfo(a, "test")
	<-done

	if len(key) != 32 {
		t.Errorf("expected 32-byte shared secret, got %d bytes", len(key))
	}
}

// TestECDH_ForwardSecrecy verifies that two separate handshakes produce
// different shared secrets (ephemeral keys, no session reuse).
func TestECDH_ForwardSecrecy(t *testing.T) {
	a1, b1 := makePair()
	a2, b2 := makePair()

	var key1, key2 []byte
	done1 := make(chan struct{})
	done2 := make(chan struct{})

	go func() { RespondECDHWithInfo(b1, "test"); close(done1) }()
	go func() { RespondECDHWithInfo(b2, "test"); close(done2) }()

	key1, _ = PerformECDHWithInfo(a1, "test")
	key2, _ = PerformECDHWithInfo(a2, "test")
	<-done1
	<-done2

	if bytes.Equal(key1, key2) {
		t.Error("two separate ECDH handshakes must produce different shared secrets (forward secrecy broken)")
	}
}

// TestECDH_WithInfo verifies that PerformECDHWithInfo and RespondECDHWithInfo
// derive matching keys when given the same HKDF info string.
func TestECDH_WithInfo(t *testing.T) {
	initiatorSide, responderSide := makePair()

	var initiatorKey, responderKey []byte
	var initiatorErr, responderErr error

	done := make(chan struct{})
	go func() {
		responderKey, responderErr = RespondECDHWithInfo(responderSide, "custom-info-label")
		close(done)
	}()

	initiatorKey, initiatorErr = PerformECDHWithInfo(initiatorSide, "custom-info-label")
	<-done

	if initiatorErr != nil {
		t.Fatalf("PerformECDHWithInfo error: %v", initiatorErr)
	}
	if responderErr != nil {
		t.Fatalf("RespondECDHWithInfo error: %v", responderErr)
	}
	if !bytes.Equal(initiatorKey, responderKey) {
		t.Errorf("shared secrets do not match with custom info label")
	}
}

// TestECDH_DomainSeparation verifies that different HKDF info labels produce
// different derived keys even for the same underlying exchange logic.
func TestECDH_DomainSeparation(t *testing.T) {
	initiatorSide, responderSide := makePair()

	var initiatorKey, responderKey []byte
	done := make(chan struct{})
	go func() {
		responderKey, _ = RespondECDHWithInfo(responderSide, "label-b")
		close(done)
	}()

	initiatorKey, _ = PerformECDHWithInfo(initiatorSide, "label-a")
	<-done

	if bytes.Equal(initiatorKey, responderKey) {
		t.Error("different HKDF info labels must produce different derived keys (domain separation failure)")
	}
}

// TestSignedECDH verifies that only the holder of the expected identity key can
// complete the exchange. An impostor is what a hostile relay would be.
func TestSignedECDH(t *testing.T) {
	exitKey, exitPub, err := ic.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	impostor, _, err := ic.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	run := func(responder ic.PrivKey, label string) (a, b []byte, err error) {
		initiatorSide, responderSide := makePair()
		done := make(chan struct{})
		go func() {
			defer close(done)
			b, _ = RespondSignedECDH(responderSide, label, responder)
		}()
		a, err = PerformSignedECDH(initiatorSide, "exit", exitPub)
		<-done
		return a, b, err
	}

	a, b, err := run(exitKey, "exit")
	if err != nil || len(a) != 32 || !bytes.Equal(a, b) {
		t.Fatalf("genuine exit: keys %x / %x, err %v", a, b, err)
	}
	if _, _, err := run(impostor, "exit"); !errors.Is(err, ErrPeerNotAuthentic) {
		t.Errorf("impostor: err = %v, want ErrPeerNotAuthentic", err)
	}
	if _, _, err := run(exitKey, "other"); !errors.Is(err, ErrPeerNotAuthentic) {
		t.Errorf("signature for another purpose: err = %v, want ErrPeerNotAuthentic", err)
	}
	if _, err := PerformSignedECDH(nil, "exit", nil); err == nil {
		t.Error("accepted a missing identity key")
	}
}
