//go:build linux

package sysproxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGSettings puts a gsettings stand-in on PATH that keeps each key in a file
// and, like the real one, prints strings quoted.
func fakeGSettings(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
f="` + dir + `/$2.$3"
if [ "$1" = get ]; then cat "$f"; exit; fi
case "$3/$4" in port/*|*/\'*) echo "$4" ;; *) echo "'$4'" ;; esac > "$f"
`
	// #nosec G306 -- the script has to be executable.
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

var company = gnomeProxy{Mode: "'manual'", Host: "'proxy.company.test'", Port: "1085"}

func setProxy(t *testing.T, p gnomeProxy) {
	t.Helper()
	if err := writeProxy(p); err != nil {
		t.Fatal(err)
	}
}

func assertProxy(t *testing.T, want gnomeProxy) {
	t.Helper()
	if got, err := readProxy(); err != nil || got != want {
		t.Errorf("proxy: got %+v (err: %v), want %+v", got, err, want)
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

func TestLinux_EnableDisableRestoresPrevious(t *testing.T) {
	for _, previous := range []gnomeProxy{company, {"'auto'", "''", "0"}} {
		fakeGSettings(t)
		path := useTempBackup(t)
		setProxy(t, previous)

		enable(t, 1088)
		assertProxy(t, gnomeProxy{"'manual'", "'127.0.0.1'", "1088"})

		disable(t)
		assertProxy(t, previous)
		assertNoBackup(t, path)
	}
}

func TestLinux_EnableAfterCrashKeepsOriginal(t *testing.T) {
	fakeGSettings(t)
	useTempBackup(t)
	setProxy(t, company)

	enable(t, 1088)
	enable(t, 1088) // crashed without Disable, then started again
	enable(t, 1099) // and again on another port
	disable(t)
	assertProxy(t, company)
}

func TestLinux_UserChangeIsLeftAlone(t *testing.T) {
	fakeGSettings(t)
	path := useTempBackup(t)
	setProxy(t, company)
	enable(t, 1088)

	changed := gnomeProxy{"'manual'", "'other.test'", "3128"}
	setProxy(t, changed)
	disable(t)
	assertProxy(t, changed)
	assertNoBackup(t, path)

	// Switched off by hand: stays off, but our address does not linger.
	setProxy(t, company)
	enable(t, 1088)
	setProxy(t, gnomeProxy{"'none'", "'127.0.0.1'", "1088"})
	disable(t)
	assertProxy(t, gnomeProxy{"'none'", company.Host, company.Port})
}

func TestLinux_WithoutBackup(t *testing.T) {
	fakeGSettings(t)
	useTempBackup(t)

	// Without a backup ShadowLink did not set the proxy, so Disable leaves it alone.
	setProxy(t, company)
	disable(t)
	assertProxy(t, company)

	// Our own leftover value is never saved as the user's.
	setProxy(t, gnomeProxy{"'manual'", "'127.0.0.1'", "1088"})
	enable(t, 1088)
	disable(t)
	assertProxy(t, gnomeProxy{"'none'", "''", "0"})
}

func TestLinux_UnwritableBackupChangesNothing(t *testing.T) {
	fakeGSettings(t)
	useUnwritableBackup(t)
	setProxy(t, company)

	if err := EnableSOCKS5("127.0.0.1", 1088); err == nil {
		t.Error("expected an error when the backup cannot be written")
	}
	assertProxy(t, company)
}

func TestLinux_MissingGSettings(t *testing.T) {
	useTempBackup(t)
	t.Setenv("PATH", t.TempDir())

	err := EnableSOCKS5("127.0.0.1", 1088)
	if err == nil || !strings.Contains(err.Error(), "all_proxy=socks5://127.0.0.1:1088") {
		t.Errorf("expected an error with the manual instruction, got %v", err)
	}
	if err := Disable(); err != nil {
		t.Errorf("Disable: %v", err)
	}
}
