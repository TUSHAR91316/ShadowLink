//go:build windows

package sysproxy

import (
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const internetSettingsPath = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// proxyBypass keeps loopback and intranet names off the proxy so local tools
// (and the ShadowLink GUI itself) keep working while the proxy is on.
// #nosec G101 -- these are proxy bypass patterns, not credentials.
const proxyBypass = "localhost;127.*;[::1];<local>"

// WinINet option codes used to tell running applications the settings changed.
const (
	internetOptionRefresh              = 37
	internetOptionSettingsChanged      = 39
	internetOptionProxySettingsChanged = 95
)

var procInternetSetOption = windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")

// proxyServerValue is the ProxyServer registry value for the local proxy.
//
// A bare "host:port" makes Windows apps use it as an HTTP proxy for every
// scheme, which the ShadowLink entry port serves alongside SOCKS5. A
// "SOCKS=host:port" entry does not work: WinINet and Chromium-based browsers
// read it as SOCKS4, which the entry proxy does not speak.
func proxyServerValue(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}

// EnableSOCKS5 points the Windows system proxy at the local ShadowLink entry
// proxy. The name is kept identical across platforms; on Windows the entry port
// is registered as an HTTP proxy (see proxyServerValue).
func EnableSOCKS5(host string, port int) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("sysproxy: open registry key: %w", err)
	}
	defer k.Close()

	if err := k.SetStringValue("ProxyServer", proxyServerValue(host, port)); err != nil {
		return fmt.Errorf("sysproxy: set proxy server: %w", err)
	}
	if err := k.SetStringValue("ProxyOverride", proxyBypass); err != nil {
		return fmt.Errorf("sysproxy: set proxy bypass list: %w", err)
	}
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return fmt.Errorf("sysproxy: enable proxy: %w", err)
	}

	notifySettingsChanged()
	return nil
}

// Disable turns the system proxy off and clears the proxy server.
func Disable() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("sysproxy: open registry key: %w", err)
	}
	defer k.Close()

	if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
		return fmt.Errorf("sysproxy: disable proxy: %w", err)
	}
	if err := k.SetStringValue("ProxyServer", ""); err != nil {
		return fmt.Errorf("sysproxy: clear proxy server: %w", err)
	}

	notifySettingsChanged()
	return nil
}

// notifySettingsChanged asks WinINet to reload proxy settings so browsers and
// other apps pick up the change without being restarted (the same sequence
// shadowsocks-windows and similar clients use). Failure is harmless: apps then
// read the new registry values the next time they start.
func notifySettingsChanged() {
	if err := procInternetSetOption.Find(); err != nil {
		return
	}
	_, _, _ = procInternetSetOption.Call(0, internetOptionProxySettingsChanged, 0, 0)
	_, _, _ = procInternetSetOption.Call(0, internetOptionSettingsChanged, 0, 0)
	_, _, _ = procInternetSetOption.Call(0, internetOptionRefresh, 0, 0)
}
