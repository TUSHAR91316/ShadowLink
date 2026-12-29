package crypto

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

func newAEAD(t testing.TB) cipher.AEAD {
	t.Helper()
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		t.Fatal(err)
	}
	return aead
}

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	aead := newAEAD(t)
	for _, size := range []int{0, 1, 1024, 64 * 1024} {
		plaintext := bytes.Repeat([]byte{7}, size)
		ct, err := EncryptWithAEAD(aead, plaintext, nil, []byte("aad"))
		if err != nil {
			t.Fatalf("encrypt %d bytes: %v", size, err)
		}
		pt, err := DecryptWithAEADInPlace(aead, ct, []byte("aad"))
		if err != nil || !bytes.Equal(pt, plaintext) {
			t.Errorf("round trip of %d bytes failed: %v", size, err)
		}
	}
}

func TestEncrypt_RandomNonce(t *testing.T) {
	aead := newAEAD(t)
	a, _ := EncryptWithAEAD(aead, []byte("same message"), nil, nil)
	b, _ := EncryptWithAEAD(aead, []byte("same message"), nil, nil)
	if bytes.Equal(a, b) {
		t.Error("two encryptions of the same plaintext must differ (nonce reuse)")
	}
}

func TestDecrypt_Rejects(t *testing.T) {
	aead := newAEAD(t)
	seal := func() []byte {
		ct, err := EncryptWithAEAD(aead, []byte("secret"), nil, []byte("aad"))
		if err != nil {
			t.Fatal(err)
		}
		return ct
	}
	tampered := seal()
	tampered[len(tampered)-1] ^= 0xFF

	cases := map[string]struct {
		aead cipher.AEAD
		ct   []byte
		aad  string
	}{
		"tampered":  {aead, tampered, "aad"},
		"wrong key": {newAEAD(t), seal(), "aad"},
		"wrong aad": {aead, seal(), "other"},
		"too short": {aead, []byte("tiny"), "aad"},
	}
	for name, c := range cases {
		if _, err := DecryptWithAEADInPlace(c.aead, c.ct, []byte(c.aad)); err == nil {
			t.Errorf("%s: decrypted without error", name)
		}
	}
}

func BenchmarkEncrypt_1KB(b *testing.B) {
	aead := newAEAD(b)
	plaintext := make([]byte, 1024)
	dst := make([]byte, 0, 1024+64)
	b.SetBytes(1024)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := EncryptWithAEAD(aead, plaintext, dst, nil); err != nil {
			b.Fatal(err)
		}
	}
}
