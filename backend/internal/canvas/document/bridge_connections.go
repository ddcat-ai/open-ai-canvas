package document

import (
	"bytes"
	"encoding/json"
	"strings"
)

const (
	legacyFrom   = "from"
	legacyTo     = "to"
	legacySource = "source"
	legacyTarget = "target"
)

var bridgeAliases = [...]string{legacyFrom, legacyTo, legacySource, legacyTarget}

// ConnectionEndpoints gives the canvas fields precedence over old bridge aliases.
func ConnectionEndpoints(edge map[string]any) (string, string) {
	endpoint := func(keys ...string) string {
		for _, name := range keys {
			id, _ := edge[name].(string)
			if id := strings.TrimSpace(id); id != "" {
				return id
			}
		}
		return ""
	}
	return endpoint("fromNodeId", legacyFrom, legacySource), endpoint("toNodeId", legacyTo, legacyTarget)
}

// NormalizeBridgeConnections preserves edge identity, order and handle metadata.
// A reconnect can claim each repaired pair once, even in a batch with retries.
func NormalizeBridgeConnections(edges []map[string]any) map[[2]string]bool {
	var repaired map[[2]string]bool
	for _, edge := range edges {
		if edge[legacyFrom] == nil && edge[legacyTo] == nil && edge[legacySource] == nil && edge[legacyTarget] == nil {
			continue
		}
		from, to := ConnectionEndpoints(edge)
		if from == "" || to == "" {
			continue
		}
		edge["fromNodeId"], edge["toNodeId"] = from, to
		for _, key := range bridgeAliases {
			delete(edge, key)
		}
		if repaired == nil {
			repaired = make(map[[2]string]bool)
		}
		repaired[[2]string{from, to}] = true
	}
	return repaired
}

// ProjectBridgeConnections also covers canvases opened before the next bridge
// write. Keep the usual, already canonical array byte-for-byte intact.
func ProjectBridgeConnections(raw json.RawMessage) (json.RawMessage, error) {
	for _, key := range bridgeAliases {
		if bytes.Contains(raw, []byte(`"`+key+`"`)) {
			return projectLegacyConnections(raw)
		}
	}
	return raw, nil
}

func projectLegacyConnections(raw json.RawMessage) (json.RawMessage, error) {
	var edges []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&edges); err != nil {
		return nil, err
	}
	if len(NormalizeBridgeConnections(edges)) == 0 {
		return raw, nil
	}
	return json.Marshal(edges)
}
