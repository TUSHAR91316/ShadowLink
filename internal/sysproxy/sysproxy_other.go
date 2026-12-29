//go:build !windows && !darwin && !linux

package sysproxy

import "fmt"

// EnableSOCKS5 reports that automatic configuration is unavailable on this OS (e.g. BSD, Solaris).
func EnableSOCKS5(host string, port int) error {
	return fmt.Errorf("sysproxy: automatic system proxy configuration is not supported on this platform; manually configure your OS proxy to SOCKS5 at %s:%d", host, port)
}

// Disable provides a no-op placeholder for unsupported platforms (e.g. BSD, Solaris).
// Returns nil always; manual configuration is required on these platforms.
func Disable() error {
	return nil
}
