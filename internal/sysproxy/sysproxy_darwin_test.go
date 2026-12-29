//go:build darwin

package sysproxy

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// fakeNetworksetup puts a networksetup stand-in on PATH, so the tests never
// change the proxy of the Mac they run on. Setting an address also switches the
// proxy on, as the real tool does.
func fakeNetworksetup(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
f="` + dir + `/$2"
case "$1" in
-listallnetworkservices)
	printf 'An asterisk (*) denotes that a network service is disabled.\nWi-Fi\nUSB LAN\n*Bluetooth PAN\n' ;;
-getsocksfirewallproxy)
	[ -f "$f.server" ] || printf 'No\n' > "$f.state"
	[ -f "$f.server" ] || printf 'Server: \nPort: 0\n' > "$f.server"
	printf 'Enabled: '; cat "$f.state" "$f.server"
	echo 'Authenticated Proxy Enabled: 0' ;;
-setsocksfirewallproxy)
	printf 'Server: %s\nPort: %s\n' "$3" "$4" > "$f.server"; echo Yes > "$f.state" ;;
-setsocksfirewallproxystate)
	if [ "$3" = on ]; then echo Yes; else echo No; fi > "$f.state" ;;
esac
`
	// #nosec G306 -- the script has to be executable.
	if err := os.WriteFile(filepath.Join(dir, "networksetup"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

var (
	company = socksProxy{true, "proxy.company.test", "1085"}
	unset   = socksProxy{false, "", "0"}
)

func setProxy(t *testing.T, service string, p socksProxy) {
	t.Helper()
	if err := writeService(service, p); err != nil {
		t.Fatal(err)
	}
}

func assertProxies(t *testing.T, wifi, usb socksProxy) {
	t.Helper()
	for service, want := range map[string]socksProxy{"Wi-Fi": wifi, "USB LAN": usb} {
		if got, err := readService(service); err != nil || got != want {
			t.Errorf("%s: got %+v (err: %v), want %+v", service, got, err, want)
		}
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

func TestDarwin_EnableDisableRestoresCompanyProxy(t *testing.T) {
	fakeNetworksetup(t)
	path := useTempBackup(t)
	setProxy(t, "Wi-Fi", company)

	enable(t, 1088)
	ours := socksProxy{true, "127.0.0.1", "1088"}
	assertProxies(t, ours, ours)

	disable(t)
	assertProxies(t, company, unset)
	assertNoBackup(t, path)
}

func TestDarwin_EnableAfterCrashKeepsOriginal(t *testing.T) {
	fakeNetworksetup(t)
	useTempBackup(t)
	setProxy(t, "Wi-Fi", company)

	enable(t, 1088)
	enable(t, 1088) // crashed without Disable, then started again
	enable(t, 1099) // and again on another port
	disable(t)
	assertProxies(t, company, unset)
}

func TestDarwin_UserChangeIsLeftAlone(t *testing.T) {
	fakeNetworksetup(t)
	path := useTempBackup(t)
	setProxy(t, "Wi-Fi", company)
	setProxy(t, "USB LAN", company)
	enable(t, 1088)

	changed := socksProxy{true, "other.test", "3128"}
	setProxy(t, "Wi-Fi", changed)
	setProxy(t, "USB LAN", socksProxy{false, "127.0.0.1", "1088"}) // switched off by hand
	disable(t)
	assertProxies(t, changed, socksProxy{false, company.Server, company.Port})
	assertNoBackup(t, path)
}

func TestDarwin_WithoutBackup(t *testing.T) {
	fakeNetworksetup(t)
	useTempBackup(t)

	// Without a backup ShadowLink did not set the proxy, so Disable leaves it alone.
	setProxy(t, "Wi-Fi", company)
	disable(t)
	assertProxies(t, company, unset)

	// Our own leftover value is never saved as the user's.
	setProxy(t, "Wi-Fi", socksProxy{true, "127.0.0.1", "1088"})
	enable(t, 1088)
	disable(t)
	assertProxies(t, unset, unset)
}

func TestDarwin_UnwritableBackupChangesNothing(t *testing.T) {
	fakeNetworksetup(t)
	useUnwritableBackup(t)
	setProxy(t, "Wi-Fi", company)

	if err := EnableSOCKS5("127.0.0.1", 1088); err == nil {
		t.Error("expected an error when the backup cannot be written")
	}
	assertProxies(t, company, unset)
}

// TestDarwin_ConcurrentEnableDisable ensures that concurrent calls to EnableSOCKS5
// and Disable do not cause data races or panics.
func TestDarwin_ConcurrentEnableDisable(t *testing.T) {
	fakeNetworksetup(t)
	useTempBackup(t)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = EnableSOCKS5("127.0.0.1", 1080)
		}()
		go func() {
			defer wg.Done()
			_ = Disable()
		}()
	}
	wg.Wait()
}
