package crypto

import (
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// EncryptWithAEAD writes [24-byte nonce][ciphertext + 16-byte tag] into dst.
// aad is authenticated but not sent; the receiver must supply the same bytes.
// If dst has sufficient capacity (len(plaintext) + 40), no heap allocation occurs.
func EncryptWithAEAD(aead cipher.AEAD, plaintext, dst, aad []byte) ([]byte, error) {
	nonceSize := aead.NonceSize()
	overhead := aead.Overhead()
	needed := nonceSize + len(plaintext) + overhead

	if cap(dst) < needed {
		dst = make([]byte, needed)
	} else {
		dst = dst[:needed]
	}

	nonce := dst[:nonceSize]
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("nonce generation: %w", err)
	}

	// Seal writes ciphertext + 16-byte tag directly after nonce in dst.
	aead.Seal(dst[nonceSize:nonceSize], nonce, plaintext, aad)
	return dst, nil
}

// DecryptWithAEADInPlace verifies and decrypts data produced by EncryptWithAEAD
// with the same aad.
// The plaintext is written directly into encrypted[nonceSize:], eliminating heap allocation.
func DecryptWithAEADInPlace(aead cipher.AEAD, encrypted, aad []byte) ([]byte, error) {
	nonceSize := aead.NonceSize()
	minLen := nonceSize + aead.Overhead()
	if len(encrypted) < minLen {
		return nil, fmt.Errorf("ciphertext too short: got %d bytes, minimum %d", len(encrypted), minLen)
	}

	nonce, ciphertext := encrypted[:nonceSize], encrypted[nonceSize:]
	// Decrypt in-place into ciphertext[:0] without heap allocations
	plaintext, err := aead.Open(ciphertext[:0], nonce, ciphertext, aad)
	if err != nil {
		// Do not expose the raw AEAD error — it may leak timing information.
		return nil, errors.New("decryption failed: authentication tag mismatch or data tampered")
	}
	return plaintext, nil
}
