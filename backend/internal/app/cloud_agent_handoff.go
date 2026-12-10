package app

import (
	"os"
	"strings"
)

const agentHandoffGateEnv = "CANVAS_AGENT_HANDOFF_GATE_FILE"

// A new instance waits behind this operator-owned file while the previous
// instance finishes its Agent sessions. It is not a cross-instance lease.
func agentHandoffGateClosed() bool {
	path := strings.TrimSpace(os.Getenv(agentHandoffGateEnv))
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	// Permission or mount errors must not accidentally admit a second owner.
	return !os.IsNotExist(err)
}
