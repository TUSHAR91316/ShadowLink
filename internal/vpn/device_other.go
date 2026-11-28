//go:build !linux && !android

package vpn

import "errors"

// StartFD is only supported where a TUN file descriptor can be handed over
// (Android VpnService and Linux).
func StartFD(fd int, mtu uint32, dial Dialer, dnsUpstream string) (*Engine, error) {
	return nil, errors.New("vpn: TUN file descriptors are not supported on this platform")
}
