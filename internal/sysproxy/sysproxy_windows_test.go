//go:build windows

package sysproxy

import (
	"reflect"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// openSettings opens the real proxy settings of the person running the tests
// and puts them back when the test ends.
func openSettings(t *testing.T) registry.Key {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsPath, registry.READ|registry.SET_VALUE)
	if err != nil {
		t.Skipf("cannot open registry for test: %v", err)
	}

	// Backup original values, independently of the code under test
	origEnable, _, err := k.GetIntegerValue("ProxyEnable")
	hasOrigEnable := err == nil
	origServer, _, err := k.GetStringValue("ProxyServer")
	hasOrigServer := err == nil
	origOverride, _, err := k.GetStringValue("ProxyOverride")
	hasOrigOverride := err == nil

	t.Cleanup(func() {
		defer k.Close()
		// Restore original state
		if hasOrigEnable {
			_ = k.SetDWordValue("ProxyEnable", uint32(origEnable))
		} else {
			_ = k.DeleteValue("ProxyEnable")
		}
		if hasOrigServer {
			_ = k.SetStringValue("ProxyServer", origServer)
		} else {
			_ = k.DeleteValue("ProxyServer")
		}
		if hasOrigOverride {
			_ = k.SetStringValue("ProxyOverride", origOverride)
		} else {
			_ = k.DeleteValue("ProxyOverride")
		}
		notifySettingsChanged()
	})
	return k
}

func setSettings(t *testing.T, k registry.Key, p proxySettings) {
	t.Helper()
	if err := restoreSettings(k, p); err != nil {
		t.Fatal(err)
	}
}

func assertSettings(t *testing.T, k registry.Key, want proxySettings) {
	t.Helper()
	got, err := readSettings(k)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		show := func(p proxySettings) []any {
			var out []any
			for _, v := range []any{p.Enable, p.Server, p.Override} {
				if rv := reflect.ValueOf(v); rv.IsNil() {
					out = append(out, "(none)")
				} else {
					out = append(out, rv.Elem().Interface())
				}
			}
			return out
		}
		t.Errorf("settings: got %q, want %q", show(got), show(want))
	}
}

func enable(t *testing.T, port int) {
	t.Helper()
	if err := EnableSOCKS5("127.0.0.1", port); err != nil {
		t.Fatalf("EnableSOCKS5 failed: %v", err)
	}
}

func disable(t *testing.T) {
	t.Helper()
	if err := Disable(); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
}

func ours(address string) proxySettings {
	return proxySettings{new(uint32(1)), new(address), new(proxyBypass)}
}

// company has no ProxyOverride, so restoring it must also delete ours.
func company() proxySettings {
	return proxySettings{Enable: new(uint32(1)), Server: new("proxy.company.test:8080")}
}

func TestWindows_EnableDisableRestoresCompanyProxy(t *testing.T) {
	k := openSettings(t)
	path := useTempBackup(t)
	setSettings(t, k, company())

	enable(t, 1088)
	assertSettings(t, k, ours("127.0.0.1:1088"))

	disable(t)
	assertSettings(t, k, company())
	assertNoBackup(t, path)
}

func TestWindows_EnableAfterCrashKeepsOriginal(t *testing.T) {
	k := openSettings(t)
	useTempBackup(t)
	setSettings(t, k, company())

	enable(t, 1088)
	enable(t, 1088) // crashed without Disable, then started again
	enable(t, 1099) // and again on another port
	assertSettings(t, k, ours("127.0.0.1:1099"))

	disable(t)
	assertSettings(t, k, company())
}

func TestWindows_UserChangeIsLeftAlone(t *testing.T) {
	k := openSettings(t)
	path := useTempBackup(t)
	setSettings(t, k, company())
	enable(t, 1088)

	changed := proxySettings{new(uint32(1)), new("other.test:3128"), new("<local>")}
	setSettings(t, k, changed)
	disable(t)
	assertSettings(t, k, changed)
	assertNoBackup(t, path)

	// A stale backup must not win over what the user has now.
	if err := saveBackup("127.0.0.1:1088", company()); err != nil {
		t.Fatal(err)
	}
	enable(t, 1088)
	disable(t)
	assertSettings(t, k, changed)
}

func TestWindows_SwitchedOffByUserStaysOff(t *testing.T) {
	k := openSettings(t)
	useTempBackup(t)
	setSettings(t, k, company())
	enable(t, 1088)
	if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
		t.Fatal(err)
	}

	disable(t)
	want := company()
	want.Enable = new(uint32(0))
	assertSettings(t, k, want)
}

func TestWindows_WithoutBackup(t *testing.T) {
	k := openSettings(t)
	useTempBackup(t)

	// Without a backup ShadowLink did not set the proxy, so Disable leaves it alone.
	setSettings(t, k, company())
	disable(t)
	assertSettings(t, k, company())

	// Our own leftover value is never saved as the user's.
	setSettings(t, k, ours("127.0.0.1:1088"))
	enable(t, 1088)
	disable(t)
	assertSettings(t, k, proxySettings{new(uint32(0)), new(""), new(proxyBypass)})
}

func TestWindows_UnwritableBackupChangesNothing(t *testing.T) {
	k := openSettings(t)
	useUnwritableBackup(t)
	setSettings(t, k, company())

	if err := EnableSOCKS5("127.0.0.1", 1088); err == nil {
		t.Error("expected an error when the backup cannot be written")
	}
	assertSettings(t, k, company())
}
