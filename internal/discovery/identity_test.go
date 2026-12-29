package discovery

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

// startID starts a service without bootstrap peers, stops it and returns its peer ID.
func startID(t *testing.T, opts ...DiscoveryOption) peer.ID {
	t.Helper()
	ds, err := NewDiscoveryService(t.Context(), 0, nil, opts...)
	if err != nil {
		t.Fatalf("NewDiscoveryService: %v", err)
	}
	_ = ds.DHT.Close()
	_ = ds.Host.Close()
	return ds.Host.ID()
}

func TestIdentityFile_KeepsIDAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "identity.key")
	first := startID(t, WithIdentityFile(path))
	if second := startID(t, WithIdentityFile(path)); second != first {
		t.Errorf("ID changed across restarts: %s then %s", first, second)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("identity directory holds %d files, want only the key", len(entries))
	}
	if runtime.GOOS != "windows" { // Windows has no Unix permission bits
		for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s has mode %o, want %o", p, got, want)
			}
		}
	}
}

func TestIdentityFile_WithoutOptionIDChanges(t *testing.T) {
	if first, second := startID(t), startID(t); first == second {
		t.Errorf("two starts without an identity file share ID %s", first)
	}
}

func TestIdentityFile_UnusableFileIsKept(t *testing.T) {
	key, _, err := crypto.GenerateKeyPair(crypto.Secp256k1, -1)
	if err != nil {
		t.Fatal(err)
	}
	wrongType, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"corrupt":    []byte("not a key"),
		"empty":      {},
		"wrong type": wrongType,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "identity.key")
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			if ds, err := NewDiscoveryService(t.Context(), 0, nil, WithIdentityFile(path)); err == nil {
				_ = ds.DHT.Close()
				_ = ds.Host.Close()
				t.Error("unusable identity file was accepted")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, content) {
				t.Error("unusable identity file was modified")
			}
		})
	}
}

func TestIdentityFile_UnsavableKeyStillStarts(t *testing.T) {
	// A regular file as the parent directory blocks creation on every OS, even for root.
	parent := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(parent, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	startID(t, WithIdentityFile(filepath.Join(parent, "identity.key")))
}
