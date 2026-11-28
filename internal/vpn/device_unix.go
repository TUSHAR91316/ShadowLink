//go:build linux || android

package vpn

import (
	"fmt"
	"strconv"

	"github.com/xjasonlyu/tun2socks/v2/core/device/fdbased"
	"golang.org/x/sys/unix"
)

// StartFD attaches the engine to an already-open TUN file descriptor, such as
// the one Android's VpnService.Builder.establish() returns. The engine takes
// ownership of fd and closes it on Stop.
func StartFD(fd int, mtu uint32, dial Dialer, dnsUpstream string) (*Engine, error) {
	if fd < 0 {
		return nil, fmt.Errorf("vpn: invalid TUN file descriptor %d", fd)
	}
	// gVisor's fd link endpoint polls the descriptor and needs non-blocking I/O.
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, fmt.Errorf("vpn: set TUN fd non-blocking: %w", err)
	}
	dev, err := fdbased.Open(strconv.Itoa(fd), mtu, 0)
	if err != nil {
		return nil, fmt.Errorf("vpn: open TUN fd: %w", err)
	}
	e, err := Start(dev, dev.Close, dial, dnsUpstream)
	if err != nil {
		dev.Close()
		return nil, err
	}
	return e, nil
}
