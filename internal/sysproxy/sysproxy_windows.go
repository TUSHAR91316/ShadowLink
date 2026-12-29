//go:build windows

package sysproxy

import (
	"errors"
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

// proxySettings are the registry values EnableSOCKS5 changes; nil means the value does not exist.
type proxySettings struct {
	Enable   *uint32 `json:"enable"`
	Server   *string `json:"server"`
	Override *string `json:"override"`
}

func (p proxySettings) isOurs(address string) bool {
	return p.Server != nil && *p.Server == address
}

func readSettings(k registry.Key) (proxySettings, error) {
	var p proxySettings
	enable, _, err := k.GetIntegerValue("ProxyEnable")
	if err == nil {
		p.Enable = new(uint32(enable)) // #nosec G115 -- ProxyEnable is a DWORD.
	} else if !errors.Is(err, registry.ErrNotExist) {
		return p, fmt.Errorf("sysproxy: read ProxyEnable: %w", err)
	}
	for name, dst := range map[string]**string{"ProxyServer": &p.Server, "ProxyOverride": &p.Override} {
		value, _, err := k.GetStringValue(name)
		if err == nil {
			*dst = &value
		} else if !errors.Is(err, registry.ErrNotExist) {
			return p, fmt.Errorf("sysproxy: read %s: %w", name, err)
		}
	}
	return p, nil
}

// restoreSettings writes ProxyServer last: until then the settings still count
// as ours, so an interrupted restore can be repeated.
func restoreSettings(k registry.Key, p proxySettings) error {
	if err := restoreString(k, "ProxyOverride", p.Override); err != nil {
		return err
	}
	var err error
	if p.Enable != nil {
		err = k.SetDWordValue("ProxyEnable", *p.Enable)
	} else {
		err = deleteValue(k, "ProxyEnable")
	}
	if err != nil {
		return fmt.Errorf("sysproxy: restore ProxyEnable: %w", err)
	}
	return restoreString(k, "ProxyServer", p.Server)
}

func restoreString(k registry.Key, name string, value *string) error {
	var err error
	if value != nil {
		err = k.SetStringValue(name, *value)
	} else {
		err = deleteValue(k, name)
	}
	if err != nil {
		return fmt.Errorf("sysproxy: restore %s: %w", name, err)
	}
	return nil
}

func deleteValue(k registry.Key, name string) error {
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// EnableSOCKS5 points the Windows system proxy at the local ShadowLink entry
// proxy. The name is kept identical across platforms; on Windows the entry port
// is registered as an HTTP proxy (see proxyServerValue). The previous settings
// are saved first so Disable can restore them.
func EnableSOCKS5(host string, port int) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("sysproxy: open registry key: %w", err)
	}
	defer k.Close()

	address := proxyServerValue(host, port)
	current, err := readSettings(k)
	if err != nil {
		return err
	}
	previous := current
	// A damaged backup counts as none here and is replaced below.
	if b, _ := loadBackup[proxySettings](); b != nil && (current.isOurs(b.Address) || current.isOurs(address)) {
		previous = b.Previous // left by a crash: the backup still has the user's settings
	} else if current.isOurs(address) {
		previous.Enable, previous.Server = new(uint32), nil // Windows may drop an empty ProxyServer, so remove it
	}
	if err := saveBackup(address, previous); err != nil {
		return err
	}

	if err := applyProxy(k, address); err != nil {
		return errors.Join(err, restoreSettings(k, previous))
	}

	notifySettingsChanged()
	return nil
}

func applyProxy(k registry.Key, address string) error {
	if err := k.SetStringValue("ProxyServer", address); err != nil {
		return fmt.Errorf("sysproxy: set proxy server: %w", err)
	}
	if err := k.SetStringValue("ProxyOverride", proxyBypass); err != nil {
		return fmt.Errorf("sysproxy: set proxy bypass list: %w", err)
	}
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return fmt.Errorf("sysproxy: enable proxy: %w", err)
	}
	return nil
}

// Disable restores the settings saved by EnableSOCKS5. Without a backup the
// current proxy is not ours, so it is left alone.
func Disable() error {
	b, err := loadBackup[proxySettings]()
	if b == nil {
		return err
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("sysproxy: open registry key: %w", err)
	}
	defer k.Close()

	current, err := readSettings(k)
	if err != nil {
		return err
	}
	if current.isOurs(b.Address) {
		previous := b.Previous
		if current.Enable == nil || *current.Enable == 0 {
			previous.Enable = current.Enable // the user switched it off meanwhile; keep their choice
		}
		if err := restoreSettings(k, previous); err != nil {
			return err
		}
		notifySettingsChanged()
	}
	return removeBackup()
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
