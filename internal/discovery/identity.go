package discovery

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"syscall"

	"github.com/libp2p/go-libp2p/core/crypto"
)

// WithIdentityFile keeps the node's peer ID across restarts by storing its
// private key at path. Intended for relay and exit nodes, whose DHT records
// outlive a restart. Entry-only nodes must not use it: without the option every
// start gets a new ID, so a client's sessions cannot be linked.
func WithIdentityFile(path string) DiscoveryOption {
	return func(o *discoveryOptions) { o.identityFile = path }
}

// loadOrCreateIdentity returns the Ed25519 key stored at path, creating it on
// first use. An unusable existing file is an error and is never overwritten; a
// new key that cannot be saved is used for this run only.
func loadOrCreateIdentity(path string) (crypto.PrivKey, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed path in the user's config directory.
	if err == nil {
		key, err := crypto.UnmarshalPrivateKey(data)
		if err != nil {
			return nil, fmt.Errorf("failed to parse identity file %q: %w", path, err)
		}
		if key.Type() != crypto.Ed25519 {
			return nil, fmt.Errorf("identity file %q holds a %s key, want Ed25519", path, key.Type())
		}
		return key, nil
	}
	// Unix reports ENOTDIR when a parent is a file (e.g. HOME=/dev/null): no key exists there either.
	if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		return nil, fmt.Errorf("failed to read identity file: %w", err)
	}

	key, _, err := crypto.GenerateKeyPair(crypto.Ed25519, -1)
	if err != nil {
		return nil, fmt.Errorf("failed to generate identity key: %w", err)
	}
	if err := saveIdentity(path, key); err != nil {
		log.Printf("Warning: peer ID will change on the next start: %v", err)
	}
	return key, nil
}

// saveIdentity writes key through a synced temp file and a rename, so a crash
// cannot leave a half-written key that would block every later start.
func saveIdentity(path string, key crypto.PrivKey) error {
	data, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		return fmt.Errorf("failed to encode identity key: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to create identity directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*") // created with mode 0600
	if err != nil {
		return fmt.Errorf("failed to create identity file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("failed to save identity file: %w", err)
	}
	return nil
}
