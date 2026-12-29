package sysproxy

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// useBackupPath keeps a test away from the real config directory.
func useBackupPath(t *testing.T, path string) {
	t.Helper()
	orig := backupPath
	backupPath = func() (string, error) { return path, nil }
	t.Cleanup(func() { backupPath = orig })
}

func useTempBackup(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shadowlink", "proxy-backup.json")
	useBackupPath(t, path)
	return path
}

// useUnwritableBackup makes saveBackup fail: the parent "directory" is a file.
func useUnwritableBackup(t *testing.T) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	useBackupPath(t, filepath.Join(file, "proxy-backup.json"))
}

func assertNoBackup(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("backup file still exists (stat err: %v)", err)
	}
}

func TestBackup_RoundTrip(t *testing.T) {
	path := useTempBackup(t)
	if b, err := loadBackup[string](); b != nil || err != nil {
		t.Fatalf("expected no backup, got %+v (err: %v)", b, err)
	}
	for _, previous := range []string{"first", "second"} { // the second save replaces a file
		if err := saveBackup("127.0.0.1:1080", previous); err != nil {
			t.Fatal(err)
		}
		if b, _ := loadBackup[string](); b == nil || b.Address != "127.0.0.1:1080" || b.Previous != previous {
			t.Fatalf("expected %q back, got %+v", previous, b)
		}
	}
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			if info, err := os.Stat(p); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s: expected mode %o, got %v (err: %v)", p, want, info, err)
			}
		}
	}

	if err := os.WriteFile(path, []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := loadBackup[string](); b != nil || err == nil {
		t.Errorf("expected an error for a damaged backup, got %+v", b)
	}

	for range 2 { // removing a missing file is fine
		if err := removeBackup(); err != nil {
			t.Fatal(err)
		}
	}
	assertNoBackup(t, path)
}

func TestParseSOCKSProxy(t *testing.T) {
	tests := []struct {
		name, out string
		want      socksProxy
		ok        bool
	}{
		{"on", "Enabled: Yes\nServer: proxy.company.test\nPort: 1085\nAuthenticated Proxy Enabled: 0\n", socksProxy{true, "proxy.company.test", "1085"}, true},
		{"off with authentication", "Enabled: No\nServer: 127.0.0.1\nPort: 1080\nAuthenticated Proxy Enabled: 1\n", socksProxy{false, "127.0.0.1", "1080"}, true},
		{"never set", "Enabled: No\nServer: \nPort: 0\nAuthenticated Proxy Enabled: 0\n", socksProxy{false, "", "0"}, true},
		{"IPv6 server", "Enabled: Yes\nServer: ::1\nPort: 1080\n", socksProxy{true, "::1", "1080"}, true},
		{"error text", "Wi-Fi 2 is not a recognized network service.\n** Error: The parameters were not valid.\n", socksProxy{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := parseSOCKSProxy(tt.out); got != tt.want || ok != tt.ok {
				t.Errorf("got %+v, %v; want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseServices(t *testing.T) {
	active, all := parseServices("An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Thunderbolt Bridge\nUSB 10/100 LAN\n")
	if want := []string{"Wi-Fi", "USB 10/100 LAN"}; !slices.Equal(active, want) {
		t.Errorf("active: got %q, want %q", active, want)
	}
	if want := []string{"Wi-Fi", "Thunderbolt Bridge", "USB 10/100 LAN"}; !slices.Equal(all, want) {
		t.Errorf("all: got %q, want %q", all, want)
	}
}

func TestUnquoteGSettings(t *testing.T) {
	for in, want := range map[string]string{
		"'manual'\n":             "manual",
		"'proxy.company.test'\n": "proxy.company.test",
		"''\n":                   "",
		"1080\n":                 "1080",
	} {
		if got := unquoteGSettings(in); got != want {
			t.Errorf("unquoteGSettings(%q) = %q, want %q", in, got, want)
		}
	}
}
