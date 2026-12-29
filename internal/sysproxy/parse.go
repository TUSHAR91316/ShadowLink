package sysproxy

import "strings"

// Output parsers for the macOS and Linux tools, untagged so they are tested on every OS.

// socksProxy is one macOS network service's SOCKS proxy setting.
type socksProxy struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Port    string `json:"port"`
}

// parseSOCKSProxy reads `networksetup -getsocksfirewallproxy <service>`. It
// reports false for anything else, since networksetup may print errors to stdout.
func parseSOCKSProxy(out string) (socksProxy, bool) {
	var p socksProxy
	ok := false
	for _, line := range strings.Split(out, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Enabled":
			p.Enabled, ok = value == "Yes", true
		case "Server":
			p.Server = value
		case "Port":
			p.Port = value
		}
	}
	return p, ok
}

// parseServices reads `networksetup -listallnetworkservices`. Services switched
// off in System Settings, which start with '*', are only in all.
func parseServices(out string) (active, all []string) {
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "An asterisk (*)") {
			continue
		}
		if strings.HasPrefix(name, "*") {
			all = append(all, strings.TrimSpace(name[1:]))
			continue
		}
		active = append(active, name)
		all = append(all, name)
	}
	return active, all
}

// unquoteGSettings strips the quotes `gsettings get` prints around strings.
func unquoteGSettings(value string) string {
	return strings.Trim(strings.TrimSpace(value), `'"`)
}
