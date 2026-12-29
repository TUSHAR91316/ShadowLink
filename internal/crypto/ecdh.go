package crypto

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	ic "github.com/libp2p/go-libp2p/core/crypto"
	"golang.org/x/crypto/hkdf"
)

// ErrPeerNotAuthentic means the other side could not prove its identity:
// someone in between answered in its place.
var ErrPeerNotAuthentic = errors.New("ecdh: peer failed to prove its identity")

// X25519KeySize is the length of an X25519 public key in bytes.
const X25519KeySize = 32

// exitSignLabel starts every signed handshake message, so a signature made here
// can never be mistaken for one the node key makes for another purpose.
const exitSignLabel = "shadowlink-v3-handshake\x00"

// PerformECDHWithInfo is the INITIATOR side of an ephemeral X25519 key exchange.
// The peer is not authenticated: use it only where libp2p has already verified
// who is at the other end of rw (entry → relay).
func PerformECDHWithInfo(rw io.ReadWriter, hkdfInfo string) ([]byte, error) {
	return doECDH(rw, true, hkdfInfo, nil, nil)
}

// RespondECDHWithInfo is the RESPONDER side of PerformECDHWithInfo.
func RespondECDHWithInfo(rw io.ReadWriter, hkdfInfo string) ([]byte, error) {
	return doECDH(rw, false, hkdfInfo, nil, nil)
}

// PerformSignedECDH is the INITIATOR side of a key exchange in which the
// responder must prove that it holds the private half of peerKey. Without this
// proof a relay could answer in the exit's place and read the traffic.
func PerformSignedECDH(rw io.ReadWriter, hkdfInfo string, peerKey ic.PubKey) ([]byte, error) {
	if peerKey == nil || peerKey.Type() != ic.Ed25519 {
		return nil, errors.New("ecdh: peer has no Ed25519 identity key")
	}
	return doECDH(rw, true, hkdfInfo, nil, peerKey)
}

// RespondSignedECDH is the RESPONDER side of PerformSignedECDH.
func RespondSignedECDH(rw io.ReadWriter, hkdfInfo string, ownKey ic.PrivKey) ([]byte, error) {
	if ownKey == nil || ownKey.Type() != ic.Ed25519 {
		return nil, errors.New("ecdh: node has no Ed25519 identity key")
	}
	return doECDH(rw, false, hkdfInfo, ownKey, nil)
}

// signedMessage is what the responder signs. Covering both ephemeral keys ties
// the signature to this one session.
func signedMessage(hkdfInfo string, initiatorPub, responderPub []byte) []byte {
	msg := append([]byte(exitSignLabel), hkdfInfo...)
	msg = append(msg, 0)
	msg = append(msg, initiatorPub...)
	return append(msg, responderPub...)
}

// doECDH performs the X25519 key exchange followed by HKDF-SHA256 key derivation.
// With signKey the responder signs the exchange; with verifyKey the initiator
// demands and checks that signature.
//
// Both parties generate a fresh ephemeral key pair per session — forward secrecy guaranteed.
// The raw X25519 shared secret is NOT used directly as an encryption key. Instead, it is
// passed through HKDF-SHA256 with hkdfInfo for domain separation, ensuring the
// derived key material is cryptographically uniform and protocol-bound.
func doECDH(rw io.ReadWriter, initiator bool, hkdfInfo string, signKey ic.PrivKey, verifyKey ic.PubKey) ([]byte, error) {
	curve := ecdh.X25519()

	// Generate a fresh, random ephemeral key pair.
	privKey, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("ecdh: key generation failed: %w", err)
	}
	ownPubBytes := privKey.PublicKey().Bytes() // always 32 bytes for X25519
	var peerPubBytes [X25519KeySize]byte

	if initiator {
		// Initiator sends its public key first, then waits for the peer's.
		if _, err := rw.Write(ownPubBytes); err != nil {
			return nil, fmt.Errorf("ecdh: failed to write public key: %w", err)
		}
		if _, err := io.ReadFull(rw, peerPubBytes[:]); err != nil {
			return nil, fmt.Errorf("ecdh: failed to read peer public key: %w", err)
		}
		if verifyKey != nil {
			var sig [ed25519.SignatureSize]byte
			if _, err := io.ReadFull(rw, sig[:]); err != nil {
				return nil, fmt.Errorf("ecdh: failed to read peer signature: %w", err)
			}
			ok, err := verifyKey.Verify(signedMessage(hkdfInfo, ownPubBytes, peerPubBytes[:]), sig[:])
			if err != nil || !ok {
				return nil, ErrPeerNotAuthentic
			}
		}
	} else {
		// Responder reads the initiator's public key first, then sends its own.
		if _, err := io.ReadFull(rw, peerPubBytes[:]); err != nil {
			return nil, fmt.Errorf("ecdh: failed to read peer public key: %w", err)
		}
		reply := ownPubBytes
		if signKey != nil {
			sig, err := signKey.Sign(signedMessage(hkdfInfo, peerPubBytes[:], ownPubBytes))
			if err != nil {
				return nil, fmt.Errorf("ecdh: signing failed: %w", err)
			}
			reply = append(reply, sig...)
		}
		if _, err := rw.Write(reply); err != nil {
			return nil, fmt.Errorf("ecdh: failed to write public key: %w", err)
		}
	}

	peerKey, err := curve.NewPublicKey(peerPubBytes[:])
	if err != nil {
		return nil, fmt.Errorf("ecdh: invalid peer public key: %w", err)
	}

	// Compute the raw X25519 shared secret. Both sides derive the same value independently.
	rawSecret, err := privKey.ECDH(peerKey)
	if err != nil {
		return nil, fmt.Errorf("ecdh: key agreement failed: %w", err)
	}
	defer func() {
		// Zeroize rawSecret memory buffer to prevent sensitive key material from lingering in heap.
		for i := range rawSecret {
			rawSecret[i] = 0
		}
	}()

	// Derive the final encryption key using HKDF-SHA256.
	// hkdfInfo provides domain separation; changing it is a breaking protocol change.
	hkdfReader := hkdf.New(sha256.New, rawSecret, nil, []byte(hkdfInfo))
	derivedKey := make([]byte, 32)
	if _, err := io.ReadFull(hkdfReader, derivedKey); err != nil {
		return nil, fmt.Errorf("ecdh: HKDF key derivation failed: %w", err)
	}

	return derivedKey, nil
}
