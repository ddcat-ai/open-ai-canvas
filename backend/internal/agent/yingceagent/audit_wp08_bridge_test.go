package yingceagent

import "testing"

func TestAuditWP08BridgeListenAddrOverride(t *testing.T) {
	t.Setenv("YINGCE_AGENT_BRIDGE_LISTEN", "")
	if got := bridgeListenAddr(); got != "0.0.0.0:0" {
		t.Fatalf("default listen addr = %q", got)
	}
	t.Setenv("YINGCE_AGENT_BRIDGE_LISTEN", " 127.0.0.1:0 ")
	if got := bridgeListenAddr(); got != "127.0.0.1:0" {
		t.Fatalf("override listen addr = %q", got)
	}
}
