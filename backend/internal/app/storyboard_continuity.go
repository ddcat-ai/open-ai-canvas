package app

import "strings"

func setCloudAgentStoryboardContinuity(row, previous map[string]any, enabled bool) error {
	if !enabled {
		delete(row, "continuityFromRowId")
		return nil
	}
	previousID := stringValue(previous["id"])
	if previousID == "" {
		return cloudAgentFieldError("continueFromPrevious", "invalid_value", "第一镜没有可承接的上镜")
	}
	row["continuityFromRowId"] = previousID
	return nil
}

func appendStoryboardContinuity(prompt, previousExit string) string {
	previousExit = strings.TrimSpace(previousExit)
	if previousExit == "" || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	block := "承接上镜：" + previousExit
	if strings.Contains("\n"+prompt+"\n", "\n"+block+"\n") {
		return prompt
	}
	return prompt + "\n" + block
}
