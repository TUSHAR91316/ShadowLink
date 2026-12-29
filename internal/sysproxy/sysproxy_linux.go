//go:build linux

package sysproxy

import (
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
)

// gnomeProxy holds the values exactly as `gsettings get` prints them, so
// restoring hands `gsettings set` its own output back.
type gnomeProxy struct {
	Mode string `json:"mode"`
	Host string `json:"host"`
	Port string `json:"port"`
}

func (p gnomeProxy) isOurs(address string) bool {
	return unquoteGSettings(p.Host)+":"+p.Port == address
}

func readProxy() (gnomeProxy, error) {
	var p gnomeProxy
	for _, v := range []struct {
		dst         *string
		schema, key string
	}{
		{&p.Mode, "org.gnome.system.proxy", "mode"},
		{&p.Host, "org.gnome.system.proxy.socks", "host"},
		{&p.Port, "org.gnome.system.proxy.socks", "port"},
	} {
		// #nosec G204 -- arguments are the constants above; no shell is invoked.
		out, err := exec.Command("gsettings", "get", v.schema, v.key).Output()
		if err != nil {
			return p, fmt.Errorf("failed to read GNOME proxy setting %s: %w", v.key, err)
		}
		*v.dst = strings.TrimSpace(string(out))
	}
	return p, nil
}

func writeProxy(p gnomeProxy) error {
	// 1. Set mode
	// #nosec G204 -- the value is passed as one argv element; no shell is invoked.
	if err := exec.Command("gsettings", "set", "org.gnome.system.proxy", "mode", p.Mode).Run(); err != nil {
		return fmt.Errorf("failed to set GNOME proxy mode to %s: %w", p.Mode, err)
	}

	// 2. Set SOCKS host
	// #nosec G204 -- host is passed as one argv element; no shell is invoked.
	if err := exec.Command("gsettings", "set", "org.gnome.system.proxy.socks", "host", p.Host).Run(); err != nil {
		return fmt.Errorf("failed to set GNOME SOCKS host: %w", err)
	}

	// 3. Set SOCKS port
	// #nosec G204 -- port is passed as one argv element; no shell is invoked.
	if err := exec.Command("gsettings", "set", "org.gnome.system.proxy.socks", "port", p.Port).Run(); err != nil {
		return fmt.Errorf("failed to set GNOME SOCKS port: %w", err)
	}
	return nil
}

// EnableSOCKS5 sets the Linux system proxy using gsettings (GNOME/desktop environments).
// The previous settings are saved first so Disable can restore them.
func EnableSOCKS5(host string, port int) error {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return fmt.Errorf("gsettings not found (headless or non-GNOME environment); manually configure your proxy or set: export all_proxy=socks5://%s:%d", host, port)
	}

	address := fmt.Sprintf("%s:%d", host, port)
	current, err := readProxy()
	if err != nil {
		return err
	}
	previous := current
	// A damaged backup counts as none here and is replaced below.
	if b, _ := loadBackup[gnomeProxy](); b != nil && (current.isOurs(b.Address) || current.isOurs(address)) {
		previous = b.Previous // left by a crash: the backup still has the user's settings
	} else if current.isOurs(address) {
		previous = gnomeProxy{Mode: "'none'", Host: "''", Port: "0"}
	}
	if err := saveBackup(address, previous); err != nil {
		return err
	}

	if err := writeProxy(gnomeProxy{Mode: "manual", Host: host, Port: fmt.Sprint(port)}); err != nil {
		return errors.Join(err, writeProxy(previous))
	}

	log.Printf("Linux GNOME system SOCKS5 proxy configured to %s", address)
	return nil
}

// Disable restores the settings saved by EnableSOCKS5. Without a backup the
// current proxy is not ours, so it is left alone.
func Disable() error {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return nil
	}

	b, err := loadBackup[gnomeProxy]()
	if b == nil {
		return err
	}

	current, err := readProxy()
	if err != nil {
		return err
	}
	if current.isOurs(b.Address) {
		previous := b.Previous
		if unquoteGSettings(current.Mode) != "manual" {
			previous.Mode = current.Mode // the user changed the mode meanwhile; keep their choice
		}
		if err := writeProxy(previous); err != nil {
			return err
		}
	}
	return removeBackup()
}
