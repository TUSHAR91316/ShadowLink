package mobile

import (
	"encoding/json"
	"testing"

	"github.com/shadowlink/core/internal/config"
)

func TestDefaultSOCKSPort(t *testing.T) {
	port := DefaultSOCKSPort()
	if port != int64(config.DefaultSOCKSPort) {
		t.Errorf("expected %d, got %d", config.DefaultSOCKSPort, port)
	}
}

func TestStartEntryNode_InvalidPort(t *testing.T) {
	_, err := StartEntryNode(-1)
	if err == nil {
		t.Error("expected error for negative port, got nil")
	}

	_, err = StartEntryNode(70000)
	if err == nil {
		t.Error("expected error for port > 65535, got nil")
	}
}

func TestStartStopEntryNode(t *testing.T) {
	node, err := StartEntryNode(0)
	if err != nil {
		t.Fatalf("StartEntryNode failed: %v", err)
	}

	port := node.SOCKSPort()
	if port <= 0 {
		t.Errorf("expected positive bound SOCKS port, got %d", port)
	}

	var stats map[string]any
	if err := json.Unmarshal([]byte(node.StatsJSON()), &stats); err != nil {
		t.Fatalf("StatsJSON is not valid JSON: %v", err)
	}
	if stats["peer_id"] == "" || stats["peer_id"] == nil {
		t.Error("StatsJSON must include the local peer ID")
	}
	if int64(stats["socks_port"].(float64)) != port {
		t.Errorf("StatsJSON socks_port = %v, want %d", stats["socks_port"], port)
	}

	if err := node.StartVPN(int64(-1), 1500); err == nil {
		t.Error("StartVPN must reject an invalid TUN descriptor")
	}
	if err := node.StartVPN(3, 100); err == nil {
		t.Error("StartVPN must reject an MTU below 576")
	}
	if node.IsVPNActive() {
		t.Error("no VPN should be active after failed starts")
	}

	node.Stop()
}
