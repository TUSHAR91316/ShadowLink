package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// backup holds what Disable needs to undo EnableSOCKS5, possibly from another
// process (--reset-proxy, or the next run after a crash).
type backup[T any] struct {
	Address  string `json:"address"` // host:port we set, to tell our value from the user's
	Previous T      `json:"previous"`
}

// backupPath is a variable so tests never touch the real config directory.
var backupPath = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "shadowlink", "proxy-backup.json"), nil
}

// loadBackup returns nil without an error when there is no backup, which means
// ShadowLink did not set the current proxy.
func loadBackup[T any]() (*backup[T], error) {
	path, err := backupPath()
	if err != nil {
		return nil, nil // saveBackup needs the same path, so nothing was ever saved
	}
	data, err := os.ReadFile(path) // #nosec G304 -- fixed path in the user's config directory.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	b := new(backup[T])
	if err == nil {
		err = json.Unmarshal(data, b)
	}
	if err != nil {
		return nil, fmt.Errorf("sysproxy: read proxy backup %s: %w", path, err)
	}
	return b, nil
}

func saveBackup[T any](address string, previous T) error {
	path, err := backupPath()
	if err != nil {
		return fmt.Errorf("sysproxy: locate proxy backup: %w", err)
	}
	data, err := json.Marshal(backup[T]{Address: address, Previous: previous})
	if err != nil {
		return fmt.Errorf("sysproxy: encode proxy backup: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("sysproxy: save proxy backup: %w", err)
	}
	// Rename so a crash mid-write cannot destroy the only copy of the user's settings.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("sysproxy: save proxy backup: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("sysproxy: save proxy backup: %w", err)
	}
	return nil
}

func removeBackup() error {
	path, err := backupPath()
	if err != nil {
		return fmt.Errorf("sysproxy: locate proxy backup: %w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("sysproxy: remove proxy backup: %w", err)
	}
	return nil
}
