//go:build darwin

package sysproxy

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os/exec"
	"slices"
	"sync"
)

// serviceMutex serializes concurrent calls to EnableSOCKS5/Disable.
var serviceMutex sync.Mutex

// listServices returns the macOS network services: the active ones, and all
// including those switched off in System Settings.
func listServices() (active, all []string, err error) {
	out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, nil, fmt.Errorf("sysproxy: list macOS network services: %w", err)
	}
	active, all = parseServices(string(out))
	return active, all, nil
}

func (p socksProxy) isOurs(address string) bool {
	return p.Server+":"+p.Port == address
}

func readService(service string) (socksProxy, error) {
	// #nosec G204 -- service is passed as one argv element; no shell is invoked.
	out, err := exec.Command("networksetup", "-getsocksfirewallproxy", service).Output()
	if err != nil {
		return socksProxy{}, fmt.Errorf("sysproxy: read proxy of %q: %w", service, err)
	}
	p, ok := parseSOCKSProxy(string(out))
	if !ok {
		return p, fmt.Errorf("sysproxy: read proxy of %q: unexpected networksetup output", service)
	}
	return p, nil
}

// writeService applies p to one service.
// shortcut: the login of a password-protected SOCKS proxy is not restored, networksetup does not reveal it.
func writeService(service string, p socksProxy) error {
	// #nosec G204 -- values are passed as separate argv elements; no shell is invoked.
	setErr := exec.Command("networksetup", "-setsocksfirewallproxy", service, p.Server, p.Port).Run()
	if p.Server == "" {
		setErr = nil // clearing the address is cosmetic; switching off below is what counts
	}
	// Setting the address also switches the proxy on, so the state always comes second.
	state := "off"
	if p.Enabled && setErr == nil {
		state = "on"
	}
	// #nosec G204 -- values are passed as separate argv elements; no shell is invoked.
	stateErr := exec.Command("networksetup", "-setsocksfirewallproxystate", service, state).Run()
	if err := errors.Join(setErr, stateErr); err != nil {
		return fmt.Errorf("sysproxy: set proxy of %q: %w", service, err)
	}
	return nil
}

// EnableSOCKS5 configures the macOS system SOCKS proxy using networksetup.
// The previous settings are saved first so Disable can restore them.
func EnableSOCKS5(host string, port int) error {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()

	services, _, err := listServices()
	if err != nil {
		return err
	}
	if len(services) == 0 {
		return fmt.Errorf("sysproxy: no active macOS network services found")
	}

	address := fmt.Sprintf("%s:%d", host, port)
	old, _ := loadBackup[map[string]socksProxy]() // a damaged backup counts as none and is replaced below
	previous := map[string]socksProxy{}
	if old != nil {
		maps.Copy(previous, old.Previous)
	}
	var readable []string
	for _, s := range services {
		current, err := readService(s)
		if err != nil {
			log.Printf("Skipping network service: %v", err)
			continue
		}
		readable = append(readable, s)
		if !current.isOurs(address) && (old == nil || !current.isOurs(old.Address)) {
			previous[s] = current
		} else if _, saved := previous[s]; !saved {
			previous[s] = socksProxy{Port: "0"}
		}
	}
	if err := saveBackup(address, previous); err != nil {
		return err
	}

	var configured []string
	for _, s := range readable {
		if err := writeService(s, socksProxy{Enabled: true, Server: host, Port: fmt.Sprint(port)}); err != nil {
			log.Printf("Skipping network service: %v", errors.Join(err, writeService(s, previous[s])))
			continue
		}
		configured = append(configured, s)
	}

	if len(configured) == 0 {
		return fmt.Errorf("sysproxy: failed to configure macOS proxy on any network service")
	}

	log.Printf("macOS system SOCKS5 proxy enabled on services: %v", configured)
	return nil
}

// Disable restores the settings saved by EnableSOCKS5. Without a backup the
// current proxy is not ours, so it is left alone.
func Disable() error {
	serviceMutex.Lock()
	defer serviceMutex.Unlock()

	b, err := loadBackup[map[string]socksProxy]()
	if b == nil {
		return err
	}
	_, all, err := listServices()
	if err != nil {
		return err
	}

	var errs []error
	for s, previous := range b.Previous {
		if !slices.Contains(all, s) {
			continue // the service was removed, nothing left to restore
		}
		current, err := readService(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !current.isOurs(b.Address) {
			continue
		}
		if !current.Enabled {
			previous.Enabled = false // the user switched it off meanwhile; keep their choice
		}
		if err := writeService(s, previous); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...) // keep the backup so a later Disable can retry
	}
	return removeBackup()
}
